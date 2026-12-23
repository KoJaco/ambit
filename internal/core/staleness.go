package core

import (
	"fmt"
	"sort"
	"strings"
)

// Staleness says whether the code an observation is about has changed since. It is a warning
// to a reader, never a gate: stale evidence still shows, marked.
type Staleness struct {
	// Unbound: the record names no commit, so nothing can be said about its age.
	Unbound bool `json:"unbound,omitempty"`
	// Stale: files in scope changed (beyond whitespace) after the record's commit.
	Stale  bool   `json:"stale,omitempty"`
	Reason string `json:"stale_reason,omitempty"`
}

// maxStaleReasonPaths bounds how many changed paths a reason names.
const maxStaleReasonPaths = 3

// changedPathsSince lists the paths whose content differs from commit since in the checkout at
// dir: committed and uncommitted changes to tracked files (whitespace-only and blank-line-only
// edits ignored) plus untracked files that are not gitignored. ok is false when since is not a
// commit of this repository (rebased away, or never fetched). Paths under .arch are left out.
func changedPathsSince(dir, since string) (paths []string, ok bool, err error) {
	if _, e := gitOut(dir, "rev-parse", "--verify", "--quiet", since+"^{commit}"); e != nil {
		return nil, false, nil
	}
	out, e := gitOut(dir, "-c", "core.quotepath=off", "diff", "--no-ext-diff", "--no-color", "--no-renames", "-w", "--ignore-blank-lines", "--numstat", "-z", since, "--", ".", ":(exclude).arch")
	if e != nil {
		return nil, true, fmt.Errorf("git diff: %w", e)
	}
	seen := map[string]bool{}
	for _, rec := range strings.Split(out, "\x00") {
		parts := strings.SplitN(rec, "\t", 3)
		if len(parts) == 3 && parts[2] != "" {
			seen[toSlash(parts[2])] = true
		}
	}
	list, e := gitOut(dir, "-c", "core.quotepath=off", "ls-files", "-z", "--others", "--exclude-standard")
	if e != nil {
		return nil, true, fmt.Errorf("git ls-files: %w", e)
	}
	for _, p := range strings.Split(list, "\x00") {
		if p = toSlash(p); p != "" && p != ".arch" && !strings.HasPrefix(p, ".arch/") {
			seen[p] = true
		}
	}
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, true, nil
}

// stalenessOf judges a record bound to commit (and, when dirty, to diffHash) against the
// checkout at dir, looking only at files matching the globs in scope. With no globs nothing can
// change under it, so it is never stale. dir without git history yields no judgement.
func stalenessOf(dir, commit string, dirty bool, diffHash string, scope []string) Staleness {
	if commit == "" {
		return Staleness{Unbound: true}
	}
	changed, ok, err := changedPathsSince(dir, commit)
	if err != nil {
		return Staleness{Reason: "could not compare with the current code: " + err.Error()}
	}
	if !ok {
		return Staleness{Stale: true, Reason: "its commit is no longer in this repository's history"}
	}
	var hits []string
	for _, p := range changed {
		if match, _ := matchGlobs(scope, p); match {
			hits = append(hits, p)
		}
	}
	if len(hits) > 0 {
		more := ""
		if len(hits) > maxStaleReasonPaths {
			more = fmt.Sprintf(" and %d more", len(hits)-maxStaleReasonPaths)
			hits = hits[:maxStaleReasonPaths]
		}
		return Staleness{Stale: true, Reason: "changed since: " + strings.Join(hits, ", ") + more}
	}
	if dirty && diffHash != "" {
		if _, now := worktreeState(dir); now != diffHash {
			return Staleness{Stale: true, Reason: "it was taken with uncommitted changes, and the working tree is different now"}
		}
	}
	return Staleness{}
}

// Acknowledgement is a reader's note that they saw a stale record and accept it.
type Acknowledgement struct {
	ID     string `json:"id"`
	By     string `json:"by,omitempty"`
	Reason string `json:"reason"`
	Commit string `json:"commit,omitempty"`
	// Dirty and DiffHash describe uncommitted changes in the tree when it was acknowledged.
	Dirty    bool   `json:"dirty,omitempty"`
	DiffHash string `json:"diff_hash,omitempty"`
}

// acknowledgementsFor maps each acknowledged record id to its latest acknowledgement.
func acknowledgementsFor(all []LedgerRecord) map[string]Acknowledgement {
	out := map[string]Acknowledgement{}
	for _, r := range all {
		if r.Kind == LedgerAcknowledge && r.Ref != "" {
			out[r.Ref] = Acknowledgement{ID: r.ID, By: r.By, Reason: r.Reason, Commit: r.Commit, Dirty: r.Dirty, DiffHash: r.DiffHash}
		}
	}
	return out
}

// applyAcknowledgement drops the stale flag when an acknowledgement covers it. An
// acknowledgement covers staleness as of the commit and tree it was made at: if the scope has
// changed again since then (committed, or uncommitted differently from then), it no longer
// applies. One with no commit covers nothing it cannot date, so it is shown but does not
// suppress.
func applyAcknowledgement(st *Staleness, ack *Acknowledgement, dir string, scope []string) {
	if ack == nil || !st.Stale || ack.Commit == "" {
		return
	}
	again := stalenessOf(dir, ack.Commit, false, "", scope)
	if again.Unbound {
		return
	}
	if !again.Stale {
		st.Stale, st.Reason = false, ""
		return
	}
	// Changes remain since that commit; they are the ones the reader already saw when the
	// tree was dirty then and is exactly the same now.
	if ack.Dirty && ack.DiffHash != "" {
		if _, now := worktreeState(dir); now == ack.DiffHash {
			st.Stale, st.Reason = false, ""
		}
	}
}

// latestObservation returns the newest observation of the given source for node id, or nil.
// Legacy verify_run and edge_proof records do not count: callers read those through the ledger
// summary.
func latestObservation(all []LedgerRecord, id NodeID, source string) *LedgerRecord {
	var out *LedgerRecord
	for i := range all {
		r := all[i]
		if r.Kind == LedgerObservation && r.Source == source && r.NodeID == id {
			out = &all[i]
		}
	}
	return out
}
