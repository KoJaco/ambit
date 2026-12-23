package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// Schema 2 ledger kinds (stage 28). Ambit stores what was observed, claimed, merged or
// amended; it never turns them into a verdict about the code. See ADR 0019.
const (
	// LedgerObservation is a mechanical fact: a verify run, a scope or deliverables check, a
	// dependent's verify run against its dependency, or a whole-repo run at a merge commit.
	LedgerObservation LedgerKind = "observation"
	// LedgerClaim is an agent's self-report ("deliverable X exists"). A claim that no
	// observation backs up is a discrepancy a reader can see.
	LedgerClaim LedgerKind = "claim"
	// LedgerMerge says a node's work was merged at a commit, with the whole-repo observations
	// taken there.
	LedgerMerge LedgerKind = "merge"
	// LedgerAmendment is a model change that records its source (a decision or a finding).
	LedgerAmendment LedgerKind = "amendment"
	// LedgerAcknowledge notes that a reader saw a stale or discrepant record and accepts it.
	LedgerAcknowledge LedgerKind = "acknowledge"
	// LedgerRename maps an old node id to its new one, so records filed under the old id stay
	// attached to the node. Written by ambit when a rename applies.
	LedgerRename LedgerKind = "rename"
)

// Observation sources.
const (
	ObsVerify       = "verify"
	ObsScope        = "scope"
	ObsDeliverables = "deliverables"
	ObsDrift        = "drift"
	ObsEdge         = "edge"
	ObsRepo         = "repo"
)

// ObsNotRunnable is the observation state for a check that could not run here. The other
// three states reuse CheckPass, CheckFail and CheckNotConfigured.
const ObsNotRunnable = "not_runnable"

var observationSourceOK = map[string]bool{
	ObsVerify: true, ObsScope: true, ObsDeliverables: true, ObsDrift: true, ObsEdge: true, ObsRepo: true,
}

func observationStateOK(s string) bool {
	switch s {
	case CheckPass, CheckFail, CheckNotConfigured, ObsNotRunnable:
		return true
	}
	return false
}

// CommitRange is the commits a record covers: Base is exclusive, Head inclusive.
type CommitRange struct {
	Base string `json:"base,omitempty"`
	Head string `json:"head,omitempty"`
}

// Fingerprint is the environment an observation was taken in, so a pass here is not read as a
// pass elsewhere. Env lists the NAMES of required environment variables and whether each was
// set; values are never recorded.
type Fingerprint struct {
	OS           string            `json:"os,omitempty"`
	Arch         string            `json:"arch,omitempty"`
	AmbitVersion string            `json:"ambit_version,omitempty"`
	Tools        map[string]string `json:"tools,omitempty"`
	Env          map[string]bool   `json:"env,omitempty"`
}

// effectiveKind is the kind a reader should treat r as: an observation of a verify run or an
// edge proof behaves like the older verify_run and edge_proof records, so the done gate and
// the summaries read old and new evidence alike.
func effectiveKind(r LedgerRecord) LedgerKind {
	if r.Kind == LedgerObservation {
		switch r.Source {
		case ObsVerify:
			return LedgerVerifyRun
		case ObsEdge:
			return LedgerEdgeProof
		}
	}
	return r.Kind
}

// observationLegacyResult maps an observation state to the older verify_run result strings.
func observationLegacyResult(r LedgerRecord) string {
	switch r.State {
	case CheckPass:
		return VerifyPassed
	case CheckFail:
		if r.Reason == "timeout" {
			return VerifyTimeout
		}
		return VerifyFailed
	case ObsNotRunnable:
		return VerifyNotRunnable
	case CheckNotConfigured:
		return CheckNotConfigured
	}
	return ""
}

// observationState maps a verify command status to an observation state and reason.
func observationState(status, reason string) (state, why string) {
	switch status {
	case VerifyPassed:
		return CheckPass, ""
	case VerifyFailed:
		return CheckFail, reason
	case VerifyTimeout:
		return CheckFail, "timeout"
	case VerifyNotRunnable:
		return ObsNotRunnable, reason
	}
	return CheckNotConfigured, reason
}

func validateObservation(r LedgerRecord) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrLedger, fmt.Sprintf(format, a...))
	}
	if r.NodeID == "" {
		return bad("observation requires node_id")
	}
	if !observationSourceOK[r.Source] {
		return bad("observation source must be verify, scope, deliverables, drift, edge or repo")
	}
	if !observationStateOK(r.State) {
		return bad("observation state must be pass, fail, not_configured or not_runnable")
	}
	if r.State == ObsNotRunnable && strings.TrimSpace(r.Reason) == "" {
		return bad("a not_runnable observation requires a reason")
	}
	switch r.Source {
	case ObsVerify, ObsRepo:
		if r.State != CheckNotConfigured && strings.TrimSpace(r.Command) == "" {
			return bad("%s observation requires command", r.Source)
		}
	case ObsEdge:
		if r.From == "" || r.To == "" || r.NodeID != r.To {
			return bad("edge observation requires from, to and node_id equal to to")
		}
	}
	return nil
}

// resolveCommit returns the full sha of a commit that exists in the repository at dir, or an
// error. A directory that is not a git repository cannot confirm anything, so the commit is
// kept as given.
func resolveCommit(dir, sha string) (string, error) {
	sha = strings.TrimSpace(sha)
	if sha == "" {
		return "", nil
	}
	if strings.HasPrefix(sha, "-") {
		return "", fmt.Errorf("%w: commit %q is not a commit id", ErrLedger, sha)
	}
	inside := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	inside.Dir = dir
	if out, err := inside.Output(); err != nil || strings.TrimSpace(string(out)) != "true" {
		return sha, nil
	}
	cmd := exec.Command("git", "rev-parse", "--verify", "--quiet", sha+"^{commit}")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: commit %q does not exist in this repository", ErrLedger, sha)
	}
	return strings.TrimSpace(string(out)), nil
}

// worktreeState reports whether the checkout at dir has changes that are not committed
// (ignoring .arch, which ambit itself writes) and a short hash identifying them.
func worktreeState(dir string) (dirty bool, diffHash string) {
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	diff := run("diff", "HEAD", "--", ".", ":(exclude).arch")
	var untracked []string
	for _, p := range strings.Split(run("ls-files", "-z", "--others", "--exclude-standard"), "\x00") {
		if p = toSlash(p); p != "" && p != ".arch" && !strings.HasPrefix(p, ".arch/") {
			untracked = append(untracked, p)
		}
	}
	if diff == "" && len(untracked) == 0 {
		return false, ""
	}
	sort.Strings(untracked)
	sum := sha256.Sum256([]byte(diff + "\x00" + strings.Join(untracked, "\x00")))
	return true, hex.EncodeToString(sum[:])[:12]
}

// stampObservation fills the commit, dirty flag and diff hash of an observation made in the
// checkout at dir, and the commit range of the node's attributed commits when it has any. A
// dirty tree is recorded, never refused. Call it with idx.mu held.
func (idx *Index) stampObservation(r *LedgerRecord, dir string) {
	if dir == "" {
		return
	}
	if head, err := revParseHead(dir); err == nil {
		r.Commit = head
	}
	r.Dirty, r.DiffHash = worktreeState(dir)
	if r.NodeID != "" {
		if rng, _ := attributedRange(dir, idx.Trunk, "", r.NodeID); rng != nil {
			r.CommitRange = rng
		}
	}
}
