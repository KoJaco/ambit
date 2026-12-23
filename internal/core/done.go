package core

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// DoneViolation is one file outside the node's scope.
type DoneViolation struct {
	Path   string `json:"path"`
	Rule   string `json:"rule"`
	Detail string `json:"detail,omitempty"`
}

// BranchFiles lists files that differ from base in the checkout at dir: committed and
// uncommitted changes to tracked files plus untracked files that are not gitignored. An
// empty base finds the merge-base with main or master (falling back to HEAD, which means
// "uncommitted work only"). Files under .arch/ are left out. The resolved base is returned.
func BranchFiles(dir, base string) (files []string, resolved string, err error) {
	if dir == "" {
		dir = "."
	}
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if msg == "" {
				msg = err.Error()
			}
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
		}
		return out.String(), nil
	}
	if _, herr := git("rev-parse", "--verify", "--quiet", "HEAD"); herr != nil {
		tree, terr := emptyTreeID(dir)
		if terr != nil {
			return nil, "", terr
		}
		base = tree
	} else if strings.HasPrefix(base, "-") {
		return nil, "", fmt.Errorf("base %q is not a git ref", base)
	} else if base == "" {
		base = "HEAD"
		for _, cand := range []string{"main", "master", "origin/main", "origin/master"} {
			if _, e := git("rev-parse", "--verify", "--quiet", cand); e != nil {
				continue
			}
			if mb, e := git("merge-base", "HEAD", cand); e == nil {
				base = strings.TrimSpace(mb)
			}
			break
		}
	}
	// Resolve to a commit id so an option-like or path-like value can never reach git diff
	// as anything but a revision.
	if sha, rerr := git("rev-parse", "--verify", "--quiet", base+"^{commit}"); rerr != nil {
		if tree, terr := git("rev-parse", "--verify", "--quiet", base+"^{tree}"); terr != nil || strings.TrimSpace(tree) == "" {
			return nil, "", fmt.Errorf("base %q is not a commit in this repository", base)
		}
	} else {
		base = strings.TrimSpace(sha)
	}
	tracked, err := git("diff", "--name-only", "--no-renames", "-z", base, "--")
	if err != nil {
		return nil, "", err
	}
	untracked, err := git("ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, "", err
	}
	seen := map[string]bool{}
	for _, list := range []string{tracked, untracked} {
		for _, p := range strings.Split(list, "\x00") {
			// The model itself (status updates, accepted proposals) is not the agent's
			// code, so it never counts as an edit outside scope.
			if p = toSlash(p); p != "" && !seen[p] && p != ".arch" && !strings.HasPrefix(p, ".arch/") {
				seen[p] = true
				files = append(files, p)
			}
		}
	}
	return files, base, nil
}

// scopeViolations checks files against the node's scope. A file outside scope that a recorded
// change note covers (plumbing made for this node: owned by a shared node or by no node) is
// allowed and reported as a warning; a note never lets a node edit another node's own files.
func (idx *Index) scopeViolations(id NodeID, files []string) (violations []DoneViolation, problems, warnings []string, err error) {
	results, err := CheckScope(id, files, idx)
	if err != nil {
		return nil, nil, nil, err
	}
	notes := idx.changeNotesFor(id)
	for _, r := range results {
		if r.Kind == KindShared {
			// A declared shared file: touching it is recorded, not a violation, and needs no note.
			warnings = append(warnings, fmt.Sprintf("%s is a shared file (shared_paths); touching it is recorded, not a violation", r.Path))
			continue
		}
		if r.Kind != KindViolation {
			continue
		}
		owner := idx.sharedOwnerOf(r.Path)
		if nid := coveringNote(notes, r.Path); nid != "" && (owner != "" || !idx.ownedByAnyNode(r.Path)) {
			warnings = append(warnings, fmt.Sprintf("%s is outside this node's scope but covered by change note %s", r.Path, nid))
			continue
		}
		v := DoneViolation{Path: r.Path}
		if len(r.Hits) > 0 {
			v.Rule, v.Detail = r.Hits[0].Rule, r.Hits[0].Detail
		}
		violations = append(violations, v)
		if owner != "" {
			problems = append(problems, fmt.Sprintf("%s is outside this node's scope but owned by shared node %s: record a change note (record_change_note with paths, reason and serves) and it will be allowed", r.Path, owner))
			continue
		}
		problems = append(problems, fmt.Sprintf("%s is outside this node's scope (%s)", r.Path, v.Rule))
	}
	return violations, problems, warnings, nil
}

// openMilestones lists the ids of milestones that are not done.
func openMilestones(n *Node) []string {
	var out []string
	for _, m := range n.Milestones {
		if m.Status != MilestoneDone {
			out = append(out, m.ID)
		}
	}
	return out
}

// globNamedByDeliverable reports whether glob matches (or equals) a declared deliverable path.
func globNamedByDeliverable(glob string, deliverables []string) bool {
	g := toSlash(glob)
	for _, d := range deliverables {
		if g == d {
			return true
		}
		if ok, err := doublestar.Match(g, d); err == nil && ok {
			return true
		}
	}
	return false
}

// onTrunkOrNoTrunk reports whether the checkout is on main or master, or the repository has
// neither, or shares no history with trunk: then HEAD is the base and committed work cannot be told apart from the base. On a
// feature branch whose head equals the merge-base there is simply nothing committed yet.
func onTrunkOrNoTrunk(dir string) bool {
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, _ := cmd.Output()
		return strings.TrimSpace(string(out))
	}
	switch run("rev-parse", "--abbrev-ref", "HEAD") {
	case "main", "master", "HEAD": // on trunk, or detached
		return true
	}
	for _, cand := range []string{"main", "master", "origin/main", "origin/master"} {
		if run("rev-parse", "--verify", "--quiet", cand) != "" {
			// Trunk exists; unrelated history (no merge-base) still leaves HEAD as the base.
			return run("merge-base", "HEAD", cand) == ""
		}
	}
	return true
}

func revParseHead(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--verify", "--quiet", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// changeNotesFor lists the change_note records that serve node id.
func (idx *Index) changeNotesFor(id NodeID) []LedgerRecord {
	all, err := idx.ReadLedger("")
	if err != nil {
		return nil
	}
	var out []LedgerRecord
	for _, r := range all {
		if r.Kind != LedgerChangeNote {
			continue
		}
		for _, s := range r.Serves {
			if s == id {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

// coveringNote returns the id of a change note whose paths include p (exact paths only).
func coveringNote(notes []LedgerRecord, p string) string {
	p = toSlash(p)
	for _, n := range notes {
		for _, g := range n.Paths {
			if toSlash(g) == p {
				return n.ID
			}
		}
	}
	return ""
}

// ownedByAnyNode reports whether any node's implementation or scope globs match p. It takes
// the lock itself: do not call it with idx.mu held.
func (idx *Index) ownedByAnyNode(p string) bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	p = toSlash(p)
	if idx.isSharedPathLocked(p) {
		return true
	}
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil {
			continue
		}
		for _, g := range EffectiveScope(n) {
			if ok, err := doublestar.Match(toSlash(g), p); err == nil && ok {
				return true
			}
		}
	}
	return false
}

// SharedOwner is the owner name reported for a file that matches config shared_paths.
const SharedOwner NodeID = "_shared"

func (idx *Index) isSharedPath(p string) bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.isSharedPathLocked(p)
}

func (idx *Index) isSharedPathLocked(p string) bool {
	p = toSlash(p)
	for _, g := range idx.SharedPaths {
		if ok, err := doublestar.Match(toSlash(g), p); err == nil && ok {
			return true
		}
	}
	return false
}

// sharedOwnerOf returns the shared node (takes the lock itself: do not call it with idx.mu
// held), the one with shared: true, whose implementation globs match p, or "".
func (idx *Index) sharedOwnerOf(p string) NodeID {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	p = toSlash(p)
	if idx.isSharedPathLocked(p) {
		return SharedOwner
	}
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil || !n.Shared {
			continue
		}
		for _, g := range n.Implementation {
			if ok, err := doublestar.Match(toSlash(g), p); err == nil && ok {
				return id
			}
		}
	}
	return ""
}
