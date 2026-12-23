package core

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// DoneOptions selects what CheckDone inspects.
type DoneOptions struct {
	// Root is where .arch lives and the default checkout to inspect.
	Root string
	// FilesDir inspects another checkout (a git worktree) of the same repository.
	FilesDir string
	// NodeID is the node being finished.
	NodeID NodeID
	// Base is the git ref the branch started from. Empty finds main or master.
	Base string
	// RunVerify also runs the node's verify commands (opt-in: they execute shell commands
	// from the model). Without it a node with verify commands reports verify as not_run.
	RunVerify bool
	// VerifyTimeoutS is the per-command timeout when RunVerify is set.
	VerifyTimeoutS int
}

// DoneViolation is one file outside the node's scope.
type DoneViolation struct {
	Path   string `json:"path"`
	Rule   string `json:"rule"`
	Detail string `json:"detail,omitempty"`
}

// DoneCompletion tells the agent what it may do next under the completion policy.
type DoneCompletion struct {
	AgentMayComplete bool `json:"agent_may_complete"`
	ReviewRequired   bool `json:"review_required"`
	// FinishStatus is the status to set when finished: needs_review, done, or empty when
	// agents may not mark nodes finished.
	FinishStatus string `json:"finish_status"`
	// Partial is true when the node declares milestones and not all are done: the node is
	// not finished, so FinishStatus is never done.
	Partial bool `json:"partial,omitempty"`
	// Reason says why FinishStatus is what it is when that is not the plain default.
	Reason string `json:"reason,omitempty"`
}

// DoneReport is the single "am I done?" answer.
type DoneReport struct {
	NodeID NodeID `json:"node_id"`
	// Pass means no problems were found (scope, drift, deliverables, and verify when run).
	// It is not evidence that the node works: read State for that.
	Pass bool `json:"pass"`
	// State is the evidence level: pass only when files changed, nothing failed, and verify
	// ran and passed. Otherwise fail, not_run (verify commands exist but were not run), or
	// not_configured (nothing to check: no changes, no usable base, or no verify commands).
	State string `json:"state"`
	// Checks lists each sub-check and the state it reached.
	Checks     []DoneCheck     `json:"checks"`
	Base       string          `json:"base"`
	Files      []string        `json:"files"`
	Violations []DoneViolation `json:"scope_violations"`
	Drift      DriftReport     `json:"drift"`
	Verify     []string        `json:"verify_commands"`
	Completion DoneCompletion  `json:"completion"`
	// Deliverables is the declared-deliverable check; absent when the node declares none.
	Deliverables *DeliverablesReport `json:"deliverables,omitempty"`
	// Milestones are the node's milestones, when it declares any.
	Milestones  []Milestone `json:"milestones,omitempty"`
	Problems    []string    `json:"problems"`
	Warnings    []string    `json:"warnings"`
	ReviewNotes string      `json:"review_notes,omitempty"`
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

// CheckDone answers "am I done?" for a node in one call: it takes the files that changed
// on the branch (not a hand-built list), checks them against the node's scope, runs drift
// limited to the node, reports contract changes, and states what the completion policy
// lets the agent do next. Pass means no scope violation and no node drift.
func CheckDone(idx *Index, opts DoneOptions) (DoneReport, error) {
	rep := DoneReport{NodeID: opts.NodeID, Files: []string{}, Violations: []DoneViolation{}, Checks: []DoneCheck{}, Problems: []string{}, Warnings: []string{}, Verify: []string{}}
	checkoutDir := opts.Root
	if opts.FilesDir != "" {
		top, err := resolveWorktree(opts.Root, opts.FilesDir)
		if err != nil {
			return rep, err
		}
		checkoutDir = top
	}
	files, base, err := BranchFiles(checkoutDir, opts.Base)
	if err != nil {
		return rep, err
	}
	rep.Base = base
	baseUnreliable := false
	if head, herr := revParseHead(checkoutDir); herr == nil && head == base && opts.Base == "" && onTrunkOrNoTrunk(checkoutDir) {
		baseUnreliable = true
		rep.Warnings = append(rep.Warnings, "no trunk branch (main or master) to compare with, or you are on it: only uncommitted changes were checked; pass base to include committed work")
	}
	rep.Files = append(rep.Files, files...)

	viol, probs, warns, err := idx.scopeViolations(opts.NodeID, files)
	if err != nil {
		return rep, err
	}
	rep.Violations = append(rep.Violations, viol...)
	rep.Problems = append(rep.Problems, probs...)
	rep.Warnings = append(rep.Warnings, warns...)

	rep.Drift, err = DriftWith(idx, DriftOptions{Root: opts.Root, FilesDir: opts.FilesDir, NodeID: opts.NodeID})
	if err != nil {
		return rep, err
	}
	idx.mu.Lock()
	var deliverables []string
	if n0 := idx.Nodes[opts.NodeID]; n0 != nil {
		deliverables = cloneStrings(n0.Deliverables)
	}
	idx.mu.Unlock()
	driftBad := false
	for _, u := range rep.Drift.Unmatched {
		if globNamedByDeliverable(u.Glob, deliverables) {
			// The file is a declared deliverable that does not exist yet; the deliverables
			// check below reports it, so it is not also an unmatched glob.
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s glob %q matches no file yet; it names a declared deliverable (checked below)", u.Field, u.Glob))
			continue
		}
		driftBad = true
		rep.Problems = append(rep.Problems, fmt.Sprintf("%s glob %q matches no file yet", u.Field, u.Glob))
	}
	for _, o := range rep.Drift.Overlaps {
		driftBad = true
		rep.Problems = append(rep.Problems, fmt.Sprintf("%s is owned by several non-nested nodes", o.Path))
	}

	if len(deliverables) > 0 {
		dr := checkDeliverablePaths(checkoutDir, opts.NodeID, deliverables)
		rep.Deliverables = &dr
		rep.Problems = append(rep.Problems, dr.Problems...)
	}

	idx.mu.Lock()
	n := idx.Nodes[opts.NodeID]
	m := idx.activeMethodLocked()
	if n != nil {
		rep.Verify = append(rep.Verify, n.Verify...)
		rep.Milestones = append(rep.Milestones, n.Milestones...)
		if idx.contractChangedLocked(n) {
			rep.Warnings = append(rep.Warnings, "a contract this node must honour changed after its status was last set; re-read get_context and re-check the implementation")
		}
		rep.Completion = DoneCompletion{AgentMayComplete: m.Completion.AgentMayComplete, ReviewRequired: reviewRequiredFor(m, n)}
		open := openMilestones(n)
		switch {
		case !m.Completion.AgentMayComplete:
			rep.ReviewNotes = "Agents may not mark nodes finished under this method: report your result to the architect."
		case len(open) > 0:
			rep.Completion.FinishStatus = string(StatusNeedsReview)
			rep.Completion.Partial = true
			rep.Completion.Reason = "milestones not done: " + strings.Join(open, ", ")
			rep.ReviewNotes = "Only part of this node is finished (" + rep.Completion.Reason + "): set needs_review, not done, and say what remains."
		case n.Risk == RiskHigh:
			rep.Completion.ReviewRequired = true
			rep.Completion.FinishStatus = string(StatusNeedsReview)
			rep.Completion.Reason = "risk is high"
			rep.ReviewNotes = "Risk is high: set needs_review, not done."
		case rep.Completion.ReviewRequired:
			rep.Completion.FinishStatus = string(StatusNeedsReview)
			rep.ReviewNotes = "Review is required: set needs_review, not done."
		default:
			rep.Completion.FinishStatus = string(StatusDone)
		}
		if n.Risk != "" {
			rep.Warnings = append(rep.Warnings, "node risk is "+n.Risk)
		}
	}
	idx.mu.Unlock()
	verifyState, verifyDetail := CheckNotConfigured, "the node has no verify commands, so nothing proves it works"
	if len(rep.Verify) > 0 {
		verifyState, verifyDetail = CheckNotRun, "verify commands exist but were not run; call run_verify"
		if opts.RunVerify {
			vr, verr := RunVerify(context.Background(), idx, VerifyOptions{Root: opts.Root, FilesDir: opts.FilesDir, NodeID: opts.NodeID, TimeoutS: opts.VerifyTimeoutS})
			if verr != nil {
				return rep, verr
			}
			verifyState, verifyDetail = vr.State, fmt.Sprintf("%d passed, %d failed, %d timed out, %d not runnable", vr.Passed, vr.Failed, vr.TimedOut, vr.NotRunnable)
			if vr.State == CheckFail {
				rep.Problems = append(rep.Problems, "verify failed: "+verifyDetail)
			}
		} else {
			rep.Warnings = append(rep.Warnings, "verify commands were not run: this result is not evidence the node works")
		}
	} else {
		rep.Warnings = append(rep.Warnings, "the node has no verify commands: this result is not evidence the node works")
	}

	scopeState, scopeDetail := CheckPass, fmt.Sprintf("%d changed file(s) checked", len(files))
	switch {
	case len(rep.Violations) > 0:
		scopeState, scopeDetail = CheckFail, fmt.Sprintf("%d file(s) outside scope", len(rep.Violations))
	case baseUnreliable:
		scopeState, scopeDetail = CheckNotConfigured, "committed work is invisible: no trunk to compare with, or you are on it; pass base"
	case len(files) == 0:
		scopeState, scopeDetail = CheckNotConfigured, "no changed files, so nothing was checked"
	}
	driftState := CheckPass
	if driftBad {
		driftState = CheckFail
	}
	delivState, delivDetail := CheckNotConfigured, "the node declares no deliverables"
	if rep.Deliverables != nil {
		delivState, delivDetail = rep.Deliverables.State, fmt.Sprintf("%d declared", rep.Deliverables.Declared)
	}
	rep.Checks = append(rep.Checks,
		DoneCheck{Name: "scope", State: scopeState, Detail: scopeDetail},
		DoneCheck{Name: "drift", State: driftState},
		DoneCheck{Name: "deliverables", State: delivState, Detail: delivDetail},
		DoneCheck{Name: "verify", State: verifyState, Detail: verifyDetail},
	)
	rep.Pass = len(rep.Problems) == 0
	rep.State = overallDoneState(rep.Checks, rep.Pass)
	return rep, nil
}

// overallDoneState is fail if anything failed; pass only when scope and verify both passed
// (deliverables and drift may be not_configured); otherwise the weaker of not_run and
// not_configured.
func overallDoneState(checks []DoneCheck, noProblems bool) string {
	if !noProblems {
		return CheckFail
	}
	state := map[string]string{}
	for _, c := range checks {
		if c.State == CheckFail {
			return CheckFail
		}
		state[c.Name] = c.State
	}
	if state["scope"] == CheckPass && state["verify"] == CheckPass {
		return CheckPass
	}
	if state["verify"] == CheckNotRun {
		return CheckNotRun
	}
	return CheckNotConfigured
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

// sharedOwnerOf returns the shared node (takes the lock itself: do not call it with idx.mu
// held), the one with shared: true, whose implementation globs match p, or "".
func (idx *Index) sharedOwnerOf(p string) NodeID {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	p = toSlash(p)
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
