package core

import (
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Commit trailers that tie a commit to the model. The prepare-commit-msg hook adds them
// (`ambit trailer`); a commit without Ambit-Node is "unattributed" and is only ever listed
// next to the attributed ones, never counted as the node's.
const (
	TrailerNode      = "Ambit-Node"
	TrailerActor     = "Ambit-Actor"
	TrailerMilestone = "Ambit-Milestone"
)

// AttributedCommit is a commit that carries an Ambit-Node trailer naming the node.
type AttributedCommit struct {
	Commit    string `json:"commit"`
	Subject   string `json:"subject,omitempty"`
	Actor     string `json:"actor,omitempty"`
	Milestone string `json:"milestone,omitempty"`
}

// UnattributedCommit is a commit with no Ambit-Node trailer whose files all fall in the
// node's scope: probably the node's work, but nothing says so.
type UnattributedCommit struct {
	Commit  string   `json:"commit"`
	Subject string   `json:"subject,omitempty"`
	Files   []string `json:"files"`
}

// Attribution is which commits on the current branch belong to a node.
type Attribution struct {
	NodeID NodeID `json:"node_id"`
	// Base is the merge-base with trunk the commits were listed from.
	Base string `json:"base,omitempty"`
	// Commits are the attributed commits, oldest first.
	Commits []AttributedCommit `json:"commits"`
	// Range is from the parent of the oldest attributed commit to the newest; nil when none.
	Range        *CommitRange         `json:"range,omitempty"`
	Unattributed []UnattributedCommit `json:"unattributed"`
	// SharedTouched lists files the attributed commits changed that sit outside the node's
	// scope and belong to a shared node. They are reported, not violations.
	SharedTouched []string `json:"shared_touched"`
	Warnings      []string `json:"warnings"`
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

// trunkBase finds the merge-base of HEAD with trunk: the configured branch, else main or
// master (local, then origin). It returns "" when there is no trunk or no shared history.
func trunkBase(dir, trunk string) string {
	cands := []string{"main", "master", "origin/main", "origin/master"}
	if trunk != "" {
		cands = []string{trunk, "origin/" + trunk}
	}
	for _, c := range cands {
		if out, err := gitOut(dir, "rev-parse", "--verify", "--quiet", c); err != nil || strings.TrimSpace(out) == "" {
			continue
		}
		if mb, err := gitOut(dir, "merge-base", "HEAD", c); err == nil {
			return strings.TrimSpace(mb)
		}
		return ""
	}
	return ""
}

const trailerFormat = "%x1e%H%x1f%s%x1f%(trailers:key=" + TrailerNode + ",valueonly,separator=%x2c)%x1f%(trailers:key=" +
	TrailerActor + ",valueonly,separator=%x2c)%x1f%(trailers:key=" + TrailerMilestone + ",valueonly,separator=%x2c)%x1f%ct"

type logCommit struct {
	sha, subject string
	nodes        []string
	actor, ms    string
	// at is the commit time in the ledger's time format, to compare with rename times.
	at    string
	files []string
}

// branchLog lists the commits after base, oldest first, with their trailers and, when
// withFiles is set, the files each changed (one git process for the whole list).
func branchLog(dir, base string, withFiles bool) ([]logCommit, error) {
	if base == "" {
		return nil, nil
	}
	args := []string{"-c", "core.quotepath=off", "log", "--reverse", "--format=" + trailerFormat}
	if withFiles {
		args = append(args, "--name-only")
	}
	args = append(args, base+"..HEAD")
	out, err := gitOut(dir, args...)
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	var commits []logCommit
	for _, rec := range strings.Split(out, "\x1e") {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		head, rest, _ := strings.Cut(rec, "\n")
		f := strings.Split(head, "\x1f")
		if len(f) < 6 {
			continue
		}
		c := logCommit{sha: f[0], subject: f[1], actor: strings.TrimSpace(f[3]), ms: strings.TrimSpace(f[4])}
		if secs, err := strconv.ParseInt(strings.TrimSpace(f[5]), 10, 64); err == nil {
			c.at = time.Unix(secs, 0).UTC().Format("2006-01-02T15:04:05.000000Z")
		}
		for _, n := range strings.Split(f[2], ",") {
			if n = strings.TrimSpace(n); n != "" {
				c.nodes = append(c.nodes, n)
			}
		}
		for _, line := range strings.Split(rest, "\n") {
			if line = toSlash(strings.TrimSpace(line)); line != "" {
				c.files = append(c.files, line)
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}

// namesNode reports whether commit c carries a trailer for node id, directly or through a
// rename: a trailer naming an old id counts for the renamed node when the commit predates the
// rename or the old id no longer exists.
func (c logCommit) namesNode(id NodeID, rn ledgerRenames) bool {
	for _, n := range c.nodes {
		if rn.id(NodeID(n), c.at) == id {
			return true
		}
	}
	return false
}

// attributedRange is the commit range of the commits naming node id after base, or nil.
func attributedRange(dir, trunk, base string, id NodeID, rn ledgerRenames) (*CommitRange, []logCommit) {
	if base == "" {
		base = trunkBase(dir, trunk)
	}
	all, err := branchLog(dir, base, false)
	if err != nil {
		return nil, nil
	}
	var mine []logCommit
	for _, c := range all {
		if c.namesNode(id, rn) {
			mine = append(mine, c)
		}
	}
	if len(mine) == 0 {
		return nil, nil
	}
	rng := &CommitRange{Head: mine[len(mine)-1].sha}
	if parent, err := gitOut(dir, "rev-parse", "--verify", "--quiet", mine[0].sha+"^"); err == nil {
		rng.Base = strings.TrimSpace(parent)
	}
	return rng, mine
}

// NodeAttribution lists the commits of the checkout at dir that belong to node id: those with
// an Ambit-Node trailer naming it, found after the merge-base with trunk (or after base when
// given). Commits without a trailer that only touch the node's scope are listed apart, as
// unattributed. On trunk itself the merge-base is HEAD, so nothing is found: pass a base.
func (idx *Index) NodeAttribution(dir string, id NodeID, base string) (Attribution, error) {
	att := Attribution{NodeID: id, Commits: []AttributedCommit{}, Unattributed: []UnattributedCommit{}, SharedTouched: []string{}, Warnings: []string{}}
	idx.mu.Lock()
	n := idx.Nodes[id]
	trunk := idx.Trunk
	rn, _ := idx.readRenamesLocked()
	var scope []string
	if n != nil {
		scope = EffectiveScope(n)
	}
	idx.mu.Unlock()
	if n == nil {
		return att, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	if dir == "" {
		dir = idx.Dir
	}
	if base == "" {
		base = trunkBase(dir, trunk)
	} else {
		// An explicit base must be a commit: never let it reach git as an option.
		if strings.HasPrefix(base, "-") {
			return att, fmt.Errorf("%w: base %q is not a git ref", ErrLedger, base)
		}
		sha, err := gitOut(dir, "rev-parse", "--verify", "--quiet", base+"^{commit}")
		if err != nil || strings.TrimSpace(sha) == "" {
			return att, fmt.Errorf("%w: base %q is not a commit in this repository", ErrLedger, base)
		}
		base = strings.TrimSpace(sha)
	}
	att.Base = base
	if base == "" {
		att.Warnings = append(att.Warnings, "no trunk branch (main or master) shares history with this checkout: no commits can be attributed; set trunk in .arch/config.json or pass a base")
		return att, nil
	}
	if head, err := revParseHead(dir); err == nil && head == base {
		att.Warnings = append(att.Warnings, "HEAD is the merge-base with trunk (you are on trunk, or nothing is committed yet): pass a base to list earlier commits")
	}
	all, err := branchLog(dir, base, true)
	if err != nil {
		return att, err
	}
	rng, mine := attributedRange(dir, trunk, base, id, rn)
	att.Range = rng
	isMine := map[string]bool{}
	for _, c := range mine {
		isMine[c.sha] = true
		att.Commits = append(att.Commits, AttributedCommit{Commit: c.sha, Subject: c.subject, Actor: c.actor, Milestone: c.ms})
	}
	shared := map[string]bool{}
	for _, c := range all {
		files := c.files
		if isMine[c.sha] {
			for _, f := range files {
				if ok, _ := matchGlobs(scope, f); ok || f == ".arch" || strings.HasPrefix(f, ".arch/") {
					continue
				}
				if idx.sharedOwnerOf(f) != "" {
					shared[f] = true
				}
			}
			continue
		}
		if len(c.nodes) > 0 || len(files) == 0 || len(scope) == 0 {
			continue
		}
		inScope := true
		for _, f := range files {
			if f == ".arch" || strings.HasPrefix(f, ".arch/") {
				continue
			}
			if ok, _ := matchGlobs(scope, f); !ok {
				inScope = false
				break
			}
		}
		if inScope {
			att.Unattributed = append(att.Unattributed, UnattributedCommit{Commit: c.sha, Subject: c.subject, Files: files})
		}
	}
	for f := range shared {
		att.SharedTouched = append(att.SharedTouched, f)
	}
	sort.Strings(att.SharedTouched)
	return att, nil
}
