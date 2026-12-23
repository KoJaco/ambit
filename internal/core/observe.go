package core

import (
	"context"
	"fmt"
	"strings"
)

// ObserveOptions selects what Observe checks and where.
type ObserveOptions struct {
	// Root is where .arch lives; FilesDir optionally names another checkout (a git worktree).
	Root     string
	FilesDir string
	NodeID   NodeID
	// Source is scope, deliverables or drift.
	Source string
	// Base is the git ref scope compares against (default: the merge-base with trunk).
	Base string
	// By says who made the observation.
	By string
}

// Observe runs one mechanical check for a node and records the outcome as an observation. The
// ledger holds the fact (which check, what state, at which commit, in which environment); ambit
// does not turn it into a verdict about the code. A check that examined nothing is recorded as
// not_configured, never as a pass.
func (idx *Index) Observe(opts ObserveOptions) (LedgerRecord, error) {
	dir, err := checkoutDir(opts.Root, opts.FilesDir)
	if err != nil {
		return LedgerRecord{}, err
	}
	rec := LedgerRecord{Kind: LedgerObservation, Source: opts.Source, NodeID: opts.NodeID, By: opts.By, Origin: OriginAmbit}
	switch opts.Source {
	case ObsScope:
		idx.mu.Lock()
		trunk := idx.Trunk
		idx.mu.Unlock()
		want := opts.Base
		if want == "" && trunk != "" {
			want = trunkBase(dir, trunk)
		}
		files, base, err := BranchFiles(dir, want)
		if err != nil {
			return rec, err
		}
		viol, probs, warns, err := idx.scopeViolations(opts.NodeID, files)
		if err != nil {
			return rec, err
		}
		rec.Command = "scope against " + base
		// With no trunk to compare against, or on trunk, the base is HEAD and only uncommitted
		// changes are visible: committed work is not examined, so this is not a pass.
		head, herr := revParseHead(dir)
		blind := herr == nil && head == base && opts.Base == "" && (trunk != "" || onTrunkOrNoTrunk(dir))
		switch {
		case blind:
			rec.State, rec.Reason = CheckNotConfigured, "no trunk to compare with, or the checkout is on it: only uncommitted changes were seen and committed work was not examined; pass a base"
		case len(files) == 0:
			rec.State, rec.Reason = CheckNotConfigured, "no changed files against "+base+": nothing was checked"
		case len(viol) > 0:
			rec.State, rec.Reason = CheckFail, joinReasons(probs)
		default:
			// Edits a change note covers are allowed; the observation says so.
			rec.State, rec.Reason = CheckPass, joinReasons(warns)
		}
	case ObsDeliverables:
		rep, err := CheckDeliverables(idx, DeliverablesOptions{Root: opts.Root, FilesDir: opts.FilesDir, NodeID: opts.NodeID})
		if err != nil {
			return rec, err
		}
		rec.State, rec.Reason = rep.State, joinReasons(rep.Problems)
	case ObsDrift:
		idx.mu.Lock()
		n := idx.Nodes[opts.NodeID]
		noGlobs := n != nil && len(n.Implementation) == 0 && len(n.Scope) == 0
		var deliverables []string
		if n != nil {
			deliverables = cloneStrings(n.Deliverables)
		}
		idx.mu.Unlock()
		if noGlobs {
			rec.State, rec.Reason = CheckNotConfigured, "the node has no implementation or scope globs: nothing was checked"
			break
		}
		rep, err := DriftWith(idx, DriftOptions{Root: opts.Root, FilesDir: opts.FilesDir, NodeID: opts.NodeID})
		if err != nil {
			return rec, err
		}
		// A glob that names a declared deliverable which does not exist yet is not an unmatched
		// glob: the deliverables observation reports the missing file.
		unmatched := 0
		for _, u := range rep.Unmatched {
			if !globNamedByDeliverable(u.Glob, deliverables) {
				unmatched++
			}
		}
		if len(rep.Unowned)+unmatched+len(rep.Overlaps) == 0 {
			rec.State = CheckPass
		} else {
			rec.State = CheckFail
			rec.Reason = fmt.Sprintf("%d unowned, %d unmatched globs, %d overlapping", len(rep.Unowned), unmatched, len(rep.Overlaps))
		}
	default:
		return rec, fmt.Errorf("%w: observe source must be scope, deliverables or drift", ErrLedger)
	}
	idx.mu.Lock()
	idx.stampObservation(&rec, dir)
	idx.mu.Unlock()
	return idx.AppendLedger(rec)
}

func joinReasons(problems []string) string {
	const max = 5
	if len(problems) > max {
		return strings.Join(problems[:max], "; ") + fmt.Sprintf("; and %d more", len(problems)-max)
	}
	return strings.Join(problems, "; ")
}

// ObserveRepo runs the repo_verify commands from config.json in the checkout at dir, which must
// be at commit (the merge commit), and records each as a `repo` observation for node. With no
// repo_verify configured it records one not_configured observation, so a merge never looks
// verified when nothing was run. It returns the records, in command order.
func (idx *Index) ObserveRepo(dir string, node NodeID, commit, by string) ([]LedgerRecord, error) {
	if dir == "" {
		dir = idx.Dir
	}
	if !idx.HasNode(node) {
		return nil, fmt.Errorf("%w: node %q does not exist", ErrLedger, node)
	}
	full, err := resolveCommit(dir, commit)
	if err != nil {
		return nil, err
	}
	if head, herr := revParseHead(dir); herr == nil && full != "" && head != full {
		return nil, fmt.Errorf("%w: the checkout is at %s, not the merge commit %s: check out the merge commit before recording its repo verification", ErrLedger, shortSHA(head), shortSHA(full))
	}
	idx.mu.Lock()
	cmds := cloneStrings(idx.RepoVerify)
	idx.mu.Unlock()
	if len(cmds) == 0 {
		rec := LedgerRecord{Kind: LedgerObservation, Source: ObsRepo, NodeID: node, By: by, Origin: OriginAmbit, State: CheckNotConfigured, Reason: "no repo_verify commands in .arch/config.json: nothing was run at the merge commit"}
		idx.mu.Lock()
		idx.stampObservation(&rec, dir)
		idx.mu.Unlock()
		out, err := idx.AppendLedger(rec)
		return []LedgerRecord{out}, err
	}
	fp, _ := environmentFingerprint(context.Background(), dir, nil)
	// The stamp is taken before the commands run: each result is about that code, and one that
	// ran while the checkout changed says so.
	start := takeStamp(dir)
	var out []LedgerRecord
	for _, c := range cmds {
		res := runOne(context.Background(), dir, c, verifyTimeout(MaxVerifyTimeoutS), nil)
		state, why := observationState(res.Status, res.Reason)
		rec := LedgerRecord{Kind: LedgerObservation, Source: ObsRepo, NodeID: node, By: by, Origin: OriginAmbit, Command: c, State: state, Reason: why, DurationMS: res.DurationMS, Fingerprint: &fp}
		idx.mu.Lock()
		idx.applyReportStamp(&rec, VerifyReport{Dir: dir, Commit: start.Commit, Dirty: start.Dirty, DiffHash: start.DiffHash, ChangedDuringRun: takeStamp(dir) != start})
		idx.mu.Unlock()
		saved, err := idx.AppendLedger(rec)
		if err != nil {
			return out, err
		}
		out = append(out, saved)
	}
	return out, nil
}

func shortSHA(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}
