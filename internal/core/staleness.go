package core

import (
	"fmt"
	"sort"
	"strings"
)

// Staleness says whether the code an observation is about has changed since. It is a warning
// to a reader, never a gate: stale evidence still shows, marked. When the age cannot be judged
// that is said too (Unknown), so "could not tell" never reads as "fresh".
type Staleness struct {
	// Unbound: the record names no commit, so nothing can be said about its age.
	Unbound bool `json:"unbound,omitempty"`
	// Unknown: the record has a commit but its age could not be judged; Reason says why (no
	// globs to compare against, git failed, a glob did not parse).
	Unknown bool `json:"age_unknown,omitempty"`
	// Stale: files in scope changed (beyond whitespace) after the record's commit.
	Stale  bool   `json:"stale,omitempty"`
	Reason string `json:"stale_reason,omitempty"`
}

// maxStaleReasonPaths bounds how many changed paths a reason names.
const maxStaleReasonPaths = 3

type changedResult struct {
	paths []string
	ok    bool
	err   error
}

// staleJudge judges records against one checkout and remembers what git said, so a readiness
// read runs each git question once however many lines ask it.
type staleJudge struct {
	dir     string
	changed map[string]changedResult
	head    string
	headOK  bool
	treeOK  bool
	dirty   bool
	hash    string
}

func newStaleJudge(dir string) *staleJudge {
	return &staleJudge{dir: dir, changed: map[string]changedResult{}}
}

func (j *staleJudge) paths(since string) changedResult {
	if r, ok := j.changed[since]; ok {
		return r
	}
	p, ok, err := changedPathsSince(j.dir, since)
	r := changedResult{p, ok, err}
	j.changed[since] = r
	return r
}

func (j *staleJudge) headSHA() string {
	if !j.headOK {
		j.head, _ = revParseHead(j.dir)
		j.headOK = true
	}
	return j.head
}

func (j *staleJudge) tree() (bool, string) {
	if !j.treeOK {
		j.dirty, j.hash = worktreeState(j.dir)
		j.treeOK = true
	}
	return j.dirty, j.hash
}

// changedPathsSince lists the paths whose content differs from commit since in the checkout at
// dir: committed and uncommitted changes to tracked files (whitespace-only and blank-line-only
// edits ignored) plus untracked files that are not gitignored. ok is false when since is not a
// commit of this checkout (rebased away, or not fetched). Paths under .arch are left out.
func changedPathsSince(dir, since string) (paths []string, ok bool, err error) {
	if _, e := gitOut(dir, "rev-parse", "--verify", "--quiet", since+"^{commit}"); e != nil {
		return nil, false, nil
	}
	out, e := gitOut(dir, "-c", "core.quotepath=off", "diff", "--no-ext-diff", "--no-color", "--no-renames", "--relative", "-w", "--ignore-blank-lines", "--numstat", "-z", since, "--", ".", ":(exclude).arch")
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
// checkout at dir, looking only at files matching globs.
func stalenessOf(dir, commit string, dirty bool, diffHash string, globs []string) Staleness {
	return newStaleJudge(dir).judge(commit, dirty, diffHash, globs)
}

func (j *staleJudge) judge(commit string, dirty bool, diffHash string, globs []string) Staleness {
	if commit == "" {
		return Staleness{Unbound: true}
	}
	known := dirty && diffHash != "" && diffHash != "unknown"
	if known && j.headSHA() == commit {
		// Taken on this commit with uncommitted changes, and the tree is exactly the same now:
		// the evidence is about what is here, whatever those changes are.
		if _, now := j.tree(); now == diffHash {
			return Staleness{}
		}
	}
	if len(globs) == 0 {
		return Staleness{Unknown: true, Reason: "no scope globs to compare against, so nothing can say whether the code changed"}
	}
	res := j.paths(commit)
	if res.err != nil {
		return Staleness{Unknown: true, Reason: "could not compare with the current code: " + res.err.Error()}
	}
	if !res.ok {
		return Staleness{Stale: true, Reason: "its commit is not in this checkout's history (rebased away, or not fetched)"}
	}
	var hits []string
	for _, p := range res.paths {
		match, err := matchGlobs(globs, p)
		if err != nil {
			return Staleness{Unknown: true, Reason: "a scope glob could not be read: " + err.Error()}
		}
		if match {
			hits = append(hits, p)
		}
	}
	if len(hits) > 0 {
		more := ""
		if len(hits) > maxStaleReasonPaths {
			more = fmt.Sprintf(" and %d more", len(hits)-maxStaleReasonPaths)
			hits = hits[:maxStaleReasonPaths]
		}
		return Staleness{Stale: true, Reason: "differs now: " + strings.Join(hits, ", ") + more}
	}
	if dirty && diffHash != "" {
		_, now := j.tree()
		if diffHash == "unknown" || now == "unknown" {
			return Staleness{Unknown: true, Reason: "it was taken with uncommitted changes and git could not say whether the tree is the same now"}
		}
		if now != diffHash {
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
// applies and the line shows stale again, with the old acknowledgement beside it. One with no
// commit covers nothing it cannot date, so it is shown but does not suppress.
func applyAcknowledgement(st *Staleness, ack *Acknowledgement, dir string, globs []string) {
	applyAcknowledgementWith(st, ack, newStaleJudge(dir), globs)
}

func applyAcknowledgementWith(st *Staleness, ack *Acknowledgement, j *staleJudge, globs []string) {
	if ack == nil || !st.Stale || ack.Commit == "" {
		return
	}
	again := j.judge(ack.Commit, ack.Dirty, ack.DiffHash, globs)
	if !again.Stale && !again.Unbound && !again.Unknown {
		st.Stale, st.Reason = false, ""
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
