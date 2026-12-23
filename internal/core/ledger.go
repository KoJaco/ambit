package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The ledger is the evidence store: reviews, findings, verify runs, owner decisions and
// change notes, kept as immutable JSON files under .arch/ledger/<target>/. Ambit stores and
// shows evidence; it does not review. Records are never edited: a finding is resolved by a
// new finding_status record that references it, so parallel worktrees only ever add files
// and git has nothing to conflict on. The directory is committed, not gitignored.

// LedgerSchema is the record schema version. Readers ignore fields they do not know.
const LedgerSchema = 2

// LedgerKind is the type of a ledger record.
type LedgerKind string

const (
	LedgerReview         LedgerKind = "review"
	LedgerFinding        LedgerKind = "finding"
	LedgerFindingStatus  LedgerKind = "finding_status"
	LedgerVerifyRun      LedgerKind = "verify_run"
	LedgerDecision       LedgerKind = "decision"
	LedgerDecisionAnswer LedgerKind = "decision_answer"
	LedgerChangeNote     LedgerKind = "change_note"
	LedgerOverride       LedgerKind = "override"
	// LedgerReport is a markdown body a node's agent hands back (a spike's findings, a design
	// note) because it cannot write the file. A human or the architect promotes it to a deliverable
	// path with a LedgerPromotion record.
	LedgerReport    LedgerKind = "report"
	LedgerPromotion LedgerKind = "promotion"
	// Stage 32: a node asks another for a change, and the request moves through statuses.
	LedgerChangeRequest LedgerKind = "change_request"
	LedgerRequestStatus LedgerKind = "request_status"
	// A node says its contract is implemented in code at a commit; ambit stamps the contract hash.
	LedgerContractConfirm LedgerKind = "contract_confirm"
	// LedgerEdgeProof records that a dependent's verify commands ran against its dependency:
	// the proof belongs to the edge between two nodes, not to either one.
	LedgerEdgeProof LedgerKind = "edge_proof"
)

// Review verdicts, finding severities and finding statuses.
const (
	VerdictApprove = "approve"
	VerdictChanges = "changes"
	VerdictBlocker = "blocker"

	SeverityBlocker = "blocker"
	SeverityMajor   = "major"
	SeverityMinor   = "minor"

	FindingOpen     = "open"
	FindingResolved = "resolved"
	FindingWaived   = "waived"
	// FindingNeedsOwner is an agent saying a finding is not its to close: it leaves the agent's
	// list and shows in the owner's inbox with the agent's reason. It is neither resolved nor
	// waived, so the finding still counts as open for the done gate.
	FindingNeedsOwner = "needs_owner"
)

// findingIsOpen reports whether a finding's latest status leaves it unresolved.
func findingIsOpen(cur string) bool {
	return cur == "" || cur == FindingOpen || cur == FindingNeedsOwner
}

// AssigneeAgent on a finding_status hands the finding to an agent. It is a mark beside the
// status, not a status: the finding stays open (so older readers and the done gate still see
// it). On a resolved or waived record it says the agent closed a finding it had been handed.
const AssigneeAgent = "agent"

// LedgerProject is the directory name for records that belong to no node.
const LedgerProject = "_project"

// ErrLedger marks a rejected ledger record.
var ErrLedger = errors.New("invalid ledger record")

// LedgerRecord is one immutable ledger entry. Which fields apply depends on Kind.
type LedgerRecord struct {
	Schema int        `json:"schema"`
	ID     string     `json:"id"`
	Kind   LedgerKind `json:"kind"`
	// NodeID is the node the record is about; empty for project-wide records.
	NodeID NodeID `json:"node_id,omitempty"`
	At     string `json:"at"`
	// By says who recorded it: a reviewer, agent, human or CI job.
	By string `json:"by,omitempty"`
	// Commit is the git commit the evidence is about.
	Commit string `json:"commit,omitempty"`

	// review
	Verdict    string   `json:"verdict,omitempty"`
	FindingIDs []string `json:"finding_ids,omitempty"`
	// finding
	Severity string `json:"severity,omitempty"`
	Location string `json:"location,omitempty"`
	Text     string `json:"text,omitempty"`
	// finding_status, decision_answer: the record being updated or answered.
	Ref string `json:"ref,omitempty"`
	// finding_status: open, resolved, waived or needs_owner.
	Status string `json:"status,omitempty"`
	// finding_status: "agent" or empty. On a finding view, the latest status record's value.
	Assignee string `json:"assignee,omitempty"`
	// verify_run
	Command    string `json:"command,omitempty"`
	Result     string `json:"result,omitempty"`
	DurationMS int    `json:"duration_ms,omitempty"`
	// decision, decision_answer
	Question string   `json:"question,omitempty"`
	Answer   string   `json:"answer,omitempty"`
	Affects  []NodeID `json:"affects,omitempty"`
	// change_note
	Paths  []string `json:"paths,omitempty"`
	Reason string   `json:"reason,omitempty"`
	Serves []NodeID `json:"serves,omitempty"`
	// TextSync (on a finding or a decision_answer) says the node's spec or contract must be
	// updated to match: the node is text_stale until its text changes or the finding is closed.
	TextSync bool `json:"text_sync,omitempty"`
	// TextHashes is set by ambit when TextSync is: the text fingerprint of each affected node at
	// record time. The node is stale while its fingerprint still equals it.
	TextHashes map[NodeID]string `json:"text_hashes,omitempty"`
	// edge_proof: the dependent (From) whose verify commands ran against its dependency (To).
	From NodeID `json:"from,omitempty"`
	To   NodeID `json:"to,omitempty"`

	// Stage 31. Origin says where an observation came from, stamped by ambit and never taken from a
	// caller: ambit ran the check, a shell or CI posted it, or an agent session posted it
	// (self-reported). Title names a report; the body is Text.
	Origin string `json:"origin,omitempty"`
	Title  string `json:"title,omitempty"`
	// BlocksSource (change_request): the filing node waits on the request; its readiness shows an
	// unmet line until the request is done or declined.
	BlocksSource bool `json:"blocks_source,omitempty"`

	// Schema 2 (stage 28). Actor and Role say who acted and in what capacity (they are
	// labels, not an access check); Milestone names the node milestone the record is about.
	Actor     string `json:"actor,omitempty"`
	Role      string `json:"role,omitempty"`
	Milestone string `json:"milestone,omitempty"`
	// CommitRange is the commits the record covers when one commit is not enough.
	CommitRange *CommitRange `json:"commit_range,omitempty"`
	// Dirty is set by ambit on an observation taken with uncommitted changes; DiffHash
	// identifies those changes.
	Dirty    bool   `json:"dirty,omitempty"`
	DiffHash string `json:"diff_hash,omitempty"`
	// Artifact points at the evidence outside the ledger: a CI run id or URL, a log, a file hash.
	Artifact string `json:"artifact,omitempty"`
	// observation: Source is what was observed, State the outcome (pass, fail, not_configured
	// or not_runnable; Reason says why when it is not a plain pass). Fingerprint is the
	// environment the check ran in.
	Source      string       `json:"source,omitempty"`
	State       string       `json:"state,omitempty"`
	Fingerprint *Fingerprint `json:"fingerprint,omitempty"`
	// merge: the observation records taken at the merge commit, and the branch merged.
	ObservationIDs []string `json:"observation_ids,omitempty"`
	Branch         string   `json:"branch,omitempty"`
}

var ledgerKindOK = map[LedgerKind]bool{
	LedgerReview: true, LedgerFinding: true, LedgerFindingStatus: true, LedgerVerifyRun: true,
	LedgerDecision: true, LedgerDecisionAnswer: true, LedgerChangeNote: true, LedgerOverride: true, LedgerEdgeProof: true,
	LedgerObservation: true, LedgerClaim: true, LedgerMerge: true, LedgerAmendment: true, LedgerAcknowledge: true, LedgerRename: true,
	LedgerReport: true, LedgerPromotion: true, LedgerChangeRequest: true, LedgerRequestStatus: true, LedgerContractConfirm: true,
}

// Observation origins (stage 31).
const (
	OriginAmbit = "ambit"
	OriginCI    = "ci"
	OriginAgent = "agent"
)

// MaxReportBytes caps a report body.
const MaxReportBytes = 64 * 1024

var ledgerIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,199}$`)

func (idx *Index) ledgerDir() string { return filepath.Join(idx.arch(), "ledger") }

func ledgerTarget(n NodeID) string {
	if n == "" {
		return LedgerProject
	}
	return string(n)
}

// AppendLedger validates a record, assigns its id and time, and writes it as a new file (ids
// are time plus random bits, so a collision is not expected). A node id must exist; records
// of a deleted node stay on disk and can still be closed by finding_status or decision_answer.
func (idx *Index) AppendLedger(r LedgerRecord) (LedgerRecord, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.appendLedgerLocked(r)
}

func (idx *Index) appendLedgerLocked(r LedgerRecord) (LedgerRecord, error) {
	if !ledgerKindOK[r.Kind] {
		return r, fmt.Errorf("%w: unknown kind %q", ErrLedger, r.Kind)
	}
	switch r.Kind {
	case LedgerFindingStatus, LedgerDecisionAnswer:
		// These close an existing record, so they name it and take its node (the node may
		// since have been deleted: the record must still be closable).
		want := LedgerFinding
		if r.Kind == LedgerDecisionAnswer {
			want = LedgerDecision
		}
		ref, err := idx.findLedgerLocked(r.Ref)
		if err != nil || ref.Kind != want {
			return r, fmt.Errorf("%w: ref %q is not an existing %s record", ErrLedger, r.Ref, want)
		}
		r.NodeID = ref.NodeID
	case LedgerAcknowledge:
		ref, err := idx.findLedgerLocked(r.Ref)
		if err != nil {
			return r, fmt.Errorf("%w: ref %q is not an existing ledger record", ErrLedger, r.Ref)
		}
		r.NodeID = ref.NodeID
	case LedgerPromotion:
		ref, err := idx.findLedgerLocked(r.Ref)
		if err != nil || ref.Kind != LedgerReport {
			return r, fmt.Errorf("%w: ref %q is not an existing report record", ErrLedger, r.Ref)
		}
		r.NodeID = ref.NodeID
	case LedgerContractConfirm:
		n := idx.Nodes[r.NodeID]
		if !ledgerIDPattern.MatchString(string(r.NodeID)) || n == nil {
			return r, fmt.Errorf("%w: node %q does not exist", ErrLedger, r.NodeID)
		}
		// Ambit stamps what was confirmed; a caller cannot confirm a different contract.
		r.Artifact = idx.contractFingerprint(r.NodeID, n.Contract)
	case LedgerChangeRequest:
		if r.From == r.To || !ledgerIDPattern.MatchString(string(r.From)) || !ledgerIDPattern.MatchString(string(r.To)) || idx.Nodes[r.From] == nil || idx.Nodes[r.To] == nil {
			return r, fmt.Errorf("%w: a change request needs two different existing nodes (from and to)", ErrLedger)
		}
		r.NodeID = r.To
	case LedgerRequestStatus:
		all, err := idx.readLedgerLocked("")
		if err != nil {
			return r, err
		}
		req, cur, ok := foldRequest(all, r.Ref)
		if !ok {
			return r, fmt.Errorf("%w: ref %q is not an existing change request", ErrLedger, r.Ref)
		}
		if err := requestTransition(cur, r.Status); err != nil {
			return r, err
		}
		r.NodeID, r.From, r.To = req.To, req.From, req.To
	case LedgerAmendment:
		ref, err := idx.findLedgerLocked(r.Ref)
		if err != nil || (ref.Kind != LedgerDecision && ref.Kind != LedgerDecisionAnswer && ref.Kind != LedgerFinding) {
			return r, fmt.Errorf("%w: an amendment's ref %q must be an existing decision, decision_answer or finding", ErrLedger, r.Ref)
		}
		if r.NodeID != "" && (!ledgerIDPattern.MatchString(string(r.NodeID)) || idx.Nodes[r.NodeID] == nil) {
			return r, fmt.Errorf("%w: node %q does not exist", ErrLedger, r.NodeID)
		}
	case LedgerRename:
		// Written by ambit while the rename applies; the new id exists, the old one is gone.
		r.NodeID = ""
	default:
		if r.NodeID != "" {
			if !ledgerIDPattern.MatchString(string(r.NodeID)) || idx.Nodes[r.NodeID] == nil {
				return r, fmt.Errorf("%w: node %q does not exist", ErrLedger, r.NodeID)
			}
		}
	}
	for _, a := range append(append([]NodeID{}, r.Affects...), r.Serves...) {
		if idx.Nodes[a] == nil {
			return r, fmt.Errorf("%w: node %q does not exist", ErrLedger, a)
		}
	}
	if !r.TextSync {
		r.TextHashes = nil
	}
	if r.Kind != LedgerEdgeProof && r.Kind != LedgerRename && r.Kind != LedgerChangeRequest && r.Kind != LedgerRequestStatus && !(r.Kind == LedgerObservation && r.Source == ObsEdge) {
		r.From, r.To = "", ""
	}
	if r.Kind != LedgerObservation && r.Kind != LedgerVerifyRun {
		r.Origin = ""
	} else if r.Origin != "" && r.Origin != OriginAmbit && r.Origin != OriginCI && r.Origin != OriginAgent {
		return r, fmt.Errorf("%w: origin must be ambit, ci or agent", ErrLedger)
	}
	if r.Kind != LedgerReport {
		r.Title = ""
	}
	if r.Kind != LedgerObservation {
		r.Source, r.State, r.Fingerprint = "", "", nil
		if r.Kind != LedgerAcknowledge {
			r.Dirty, r.DiffHash = false, ""
		}
	}
	if r.Kind == LedgerAcknowledge && r.Commit != "" {
		// A client-supplied commit is trusted for the commit only; the tree state is ambit's.
		r.Dirty, r.DiffHash = false, ""
	}
	if r.Kind != LedgerMerge {
		r.ObservationIDs, r.Branch = nil, ""
	}
	if r.Kind == LedgerAcknowledge && r.Commit == "" {
		// An acknowledgement covers staleness as of the commit it was made at.
		st := takeStamp(idx.Dir)
		r.Commit, r.Dirty, r.DiffHash = st.Commit, st.Dirty, st.DiffHash
	}
	if r.Commit != "" {
		full, err := resolveCommit(idx.Dir, r.Commit)
		if err != nil {
			return r, err
		}
		r.Commit = full
	}
	if cr := r.CommitRange; cr != nil {
		base, err := resolveCommit(idx.Dir, cr.Base)
		if err != nil {
			return r, err
		}
		head, err := resolveCommit(idx.Dir, cr.Head)
		if err != nil {
			return r, err
		}
		r.CommitRange = &CommitRange{Base: base, Head: head}
	}
	if r.Kind == LedgerClaim {
		for i, p := range r.Paths {
			clean, err := cleanRelPath("claim paths", p)
			if err != nil || clean == "" || strings.ContainsAny(clean, "*?[]{}") {
				return r, fmt.Errorf("%w: claim path %q must be an exact repo-relative path (no globs, nothing absolute or escaping the repo)", ErrLedger, p)
			}
			r.Paths[i] = clean
		}
	}
	if r.Kind == LedgerChangeNote {
		// Notes name exact repo paths only: no globs, nothing absolute, nothing escaping the
		// repo, nothing in the model. A note records a plumbing edit; it is not a scope grant.
		for i, p := range r.Paths {
			clean, err := cleanRelPath("change_note paths", p)
			if err != nil || clean == "" || strings.ContainsAny(clean, "*?[]{}") || clean == ".arch" || strings.HasPrefix(clean, ".arch/") {
				return r, fmt.Errorf("%w: change_note path %q must be an exact repo-relative file path (no globs, not under .arch)", ErrLedger, p)
			}
			r.Paths[i] = clean
		}
	}
	if err := validateLedger(r); err != nil {
		return r, err
	}
	if (r.Kind == LedgerEdgeProof || (r.Kind == LedgerObservation && r.Source == ObsEdge)) && (idx.Nodes[r.From] == nil || idx.Nodes[r.To] == nil) {
		return r, fmt.Errorf("%w: edge nodes must exist", ErrLedger)
	}
	if r.Kind == LedgerMerge {
		for _, oid := range r.ObservationIDs {
			o, err := idx.findLedgerLocked(oid)
			if err != nil || o.Kind != LedgerObservation || o.Source != ObsRepo || o.Commit != r.Commit {
				return r, fmt.Errorf("%w: observation_ids entry %q is not a repo observation taken at the merge commit", ErrLedger, oid)
			}
		}
	}
	if r.TextSync {
		r.TextHashes = map[NodeID]string{}
		targets := []NodeID{r.NodeID}
		if r.Kind == LedgerDecisionAnswer {
			if d, err := idx.findLedgerLocked(r.Ref); err == nil {
				targets = append(targets, d.NodeID)
				targets = append(targets, d.Affects...)
			}
		}
		for _, t := range targets {
			if t != "" && idx.Nodes[t] != nil {
				r.TextHashes[t] = idx.textFingerprintLocked(idx.Nodes[t])
			}
		}
		if len(r.TextHashes) == 0 {
			return r, fmt.Errorf("%w: text_sync needs a node the text belongs to", ErrLedger)
		}
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return r, err
	}
	now := ledgerNow()
	r.Schema = LedgerSchema
	r.At = now.Format("2006-01-02T15:04:05.000000Z")
	r.ID = fmt.Sprintf("%s-%s-%s", now.Format("20060102T150405.000000Z"), r.Kind, hex.EncodeToString(b[:]))
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return r, err
	}
	path := filepath.Join(idx.ledgerDir(), ledgerTarget(r.NodeID), r.ID+".json")
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return r, err
	}
	if r.Kind == LedgerObservation {
		// The older result string, for readers of verify evidence (not stored).
		r.Result = observationLegacyResult(r)
	}
	return r, nil
}

var (
	ledgerClockMu sync.Mutex
	ledgerLast    time.Time
)

// ledgerNow is the current time in microseconds, strictly increasing within the process so
// records written in quick succession keep their order when sorted by time.
func ledgerNow() time.Time {
	ledgerClockMu.Lock()
	defer ledgerClockMu.Unlock()
	now := time.Now().UTC().Truncate(time.Microsecond)
	if !now.After(ledgerLast) {
		now = ledgerLast.Add(time.Microsecond)
	}
	ledgerLast = now
	return now
}

func validateLedger(r LedgerRecord) error {
	if r.TextSync && r.Kind != LedgerFinding && r.Kind != LedgerDecisionAnswer {
		return fmt.Errorf("%w: text_sync applies to findings and decision answers only", ErrLedger)
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrLedger, fmt.Sprintf(format, a...))
	}
	need := func(field, v string) error {
		if strings.TrimSpace(v) == "" {
			return bad("%s requires %s", r.Kind, field)
		}
		return nil
	}
	switch r.Kind {
	case LedgerReview:
		if r.NodeID == "" {
			return bad("review requires node_id")
		}
		if r.Verdict != VerdictApprove && r.Verdict != VerdictChanges && r.Verdict != VerdictBlocker {
			return bad("review verdict must be approve, changes or blocker")
		}
		return need("by", r.By)
	case LedgerFinding:
		if r.NodeID == "" {
			return bad("finding requires node_id")
		}
		if r.Severity != SeverityBlocker && r.Severity != SeverityMajor && r.Severity != SeverityMinor {
			return bad("finding severity must be blocker, major or minor")
		}
		return need("text", r.Text)
	case LedgerFindingStatus:
		if r.Status != FindingOpen && r.Status != FindingResolved && r.Status != FindingWaived && r.Status != FindingNeedsOwner {
			return bad("finding_status status must be open, resolved, waived or needs_owner")
		}
		if r.Status == FindingNeedsOwner {
			if r.Assignee != "" {
				return bad("a needs_owner finding_status leaves the agent's list: assignee must be empty")
			}
			if err := need("reason", r.Reason); err != nil {
				return err
			}
		}
		if r.Assignee != "" && r.Assignee != AssigneeAgent {
			return bad("finding_status assignee must be agent or empty")
		}
		if r.Status == FindingWaived {
			if err := need("reason", r.Reason); err != nil {
				return err
			}
		}
		return need("ref", r.Ref)
	case LedgerVerifyRun:
		if r.NodeID == "" {
			return bad("verify_run requires node_id")
		}
		switch r.Result {
		case VerifyPassed, VerifyFailed, VerifyTimeout, VerifyNotRunnable, CheckNotConfigured:
		default:
			return bad("verify_run result must be passed, failed, timeout, not_runnable or not_configured")
		}
		return need("command", r.Command)
	case LedgerDecision:
		return need("question", r.Question)
	case LedgerDecisionAnswer:
		if err := need("ref", r.Ref); err != nil {
			return err
		}
		return need("answer", r.Answer)
	case LedgerChangeNote:
		if len(r.Paths) == 0 {
			return bad("change_note requires paths")
		}
		if err := need("reason", r.Reason); err != nil {
			return err
		}
		if len(r.Serves) == 0 {
			return bad("change_note requires serves (the nodes the change is for)")
		}
	case LedgerObservation:
		return validateObservation(r)
	case LedgerClaim:
		if r.NodeID == "" {
			return bad("claim requires node_id")
		}
		return need("text", r.Text)
	case LedgerReport:
		if r.NodeID == "" {
			return bad("report requires node_id")
		}
		if err := need("title", r.Title); err != nil {
			return err
		}
		if err := need("text", r.Text); err != nil {
			return err
		}
		if len(r.Text) > MaxReportBytes {
			return bad("a report body is limited to %d bytes", MaxReportBytes)
		}
	case LedgerContractConfirm:
		if r.NodeID == "" {
			return bad("contract_confirm requires node_id")
		}
		return need("commit", r.Commit)
	case LedgerChangeRequest:
		if r.From == "" || r.To == "" {
			return bad("change_request requires from and to nodes")
		}
		return need("text", r.Text)
	case LedgerRequestStatus:
		if err := need("ref", r.Ref); err != nil {
			return err
		}
		switch r.Status {
		case RequestAccepted, RequestDone:
		case RequestDeclined:
			return need("reason", r.Reason)
		default:
			return bad("request_status must be accepted, declined or done")
		}
	case LedgerPromotion:
		if len(r.Paths) != 1 {
			return bad("promotion requires exactly one path")
		}
		return need("ref", r.Ref)
	case LedgerMerge:
		if r.NodeID == "" {
			return bad("merge requires node_id")
		}
		return need("commit", r.Commit)
	case LedgerAmendment:
		if r.NodeID == "" {
			return bad("amendment requires node_id")
		}
		if err := need("ref", r.Ref); err != nil {
			return err
		}
		return need("text", r.Text)
	case LedgerAcknowledge:
		if err := need("ref", r.Ref); err != nil {
			return err
		}
		return need("reason", r.Reason)
	case LedgerRename:
		if !ledgerIDPattern.MatchString(string(r.From)) || !ledgerIDPattern.MatchString(string(r.To)) || r.From == r.To {
			return bad("rename requires distinct from and to node ids")
		}
	case LedgerEdgeProof:
		if r.From == "" || r.To == "" || r.NodeID != r.To {
			return bad("edge_proof requires from, to and node_id equal to to")
		}
		switch r.Result {
		case VerifyPassed, VerifyFailed, VerifyTimeout, VerifyNotRunnable, CheckNotConfigured:
		default:
			return bad("edge_proof result must be passed, failed, timeout, not_runnable or not_configured")
		}
		return need("command", r.Command)
	case LedgerOverride:
		if r.NodeID == "" {
			return bad("override requires node_id")
		}
		if err := need("reason", r.Reason); err != nil {
			return err
		}
		return need("by", r.By)
	}
	return nil
}

// ReadLedger returns the records for one node (or the project-wide ones when node is
// LedgerProject), or all records when node is empty, ordered by time then id. Unreadable or
// unknown files are skipped, so a newer schema never breaks an older reader.
func (idx *Index) ReadLedger(node NodeID) ([]LedgerRecord, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.readLedgerLocked(node)
}

func (idx *Index) readLedgerLocked(node NodeID) ([]LedgerRecord, error) {
	root := idx.ledgerDir()
	if node != "" && !ledgerIDPattern.MatchString(string(node)) && string(node) != LedgerProject {
		return nil, fmt.Errorf("%w: bad node id %q", ErrLedger, node)
	}
	renames, err := idx.readRenamesLocked()
	if err != nil {
		return nil, err
	}
	var dirs []string
	if node != "" {
		// A renamed node's older records sit under its earlier ids.
		for _, id := range renames.idsFor(node) {
			dirs = append(dirs, filepath.Join(root, string(id)))
		}
	} else {
		entries, err := os.ReadDir(root)
		if err != nil {
			if os.IsNotExist(err) {
				return []LedgerRecord{}, nil
			}
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				dirs = append(dirs, filepath.Join(root, e.Name()))
			}
		}
	}
	out := []LedgerRecord{}
	for _, d := range dirs {
		recs, err := idx.readLedgerDirLocked(d)
		if err != nil {
			return nil, err
		}
		for _, r := range recs {
			renames.resolve(&r)
			if node != "" && r.NodeID != node && !(node == LedgerProject && r.NodeID == "") {
				continue
			}
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// ledgerCacheEntry is a parsed record file, valid while its size and modification time hold.
type ledgerCacheEntry struct {
	modNano int64
	size    int64
	rec     LedgerRecord
	ok      bool
}

// readLedgerDirLocked parses the record files in one directory. Files are cached by path,
// size and modification time, so a read costs a stat per file instead of a parse. Unreadable
// or unknown files are skipped. The result holds copies: callers may change them.
func (idx *Index) readLedgerDirLocked(d string) ([]LedgerRecord, error) {
	files, err := os.ReadDir(d)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if idx.ledgerCache == nil {
		idx.ledgerCache = map[string]ledgerCacheEntry{}
	}
	var out []LedgerRecord
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		path := filepath.Join(d, f.Name())
		info, err := f.Info()
		if err != nil {
			continue
		}
		ent, hit := idx.ledgerCache[path]
		if !hit || ent.modNano != info.ModTime().UnixNano() || ent.size != info.Size() {
			ent = ledgerCacheEntry{modNano: info.ModTime().UnixNano(), size: info.Size()}
			if data, err := os.ReadFile(path); err == nil {
				var r LedgerRecord
				if json.Unmarshal(data, &r) == nil && r.ID != "" && ledgerKindOK[r.Kind] {
					ent.rec, ent.ok = r, true
				}
			}
			idx.ledgerCache[path] = ent
		}
		if !ent.ok {
			continue
		}
		r := ent.rec
		if r.Kind == LedgerObservation {
			r.Result = observationLegacyResult(r)
		}
		out = append(out, r)
	}
	return out, nil
}

// LedgerFindingView is a finding with its current status.
type LedgerFindingView struct {
	LedgerRecord
	// Current is open, resolved or waived, from the latest finding_status for it.
	Current string `json:"current"`
}

// LedgerDecisionView is a decision and its answer, if any.
type LedgerDecisionView struct {
	LedgerRecord
	Answered bool   `json:"answered"`
	Answer   string `json:"answer_text,omitempty"`
}

// LedgerSummary is what is true about a node, computed from its records.
type LedgerSummary struct {
	NodeID        NodeID               `json:"node_id"`
	OpenFindings  []LedgerFindingView  `json:"open_findings"`
	OpenDecisions []LedgerDecisionView `json:"open_decisions"`
	// LatestReview is the most recent review, nil when none.
	LatestReview *LedgerRecord `json:"latest_review,omitempty"`
	// Approved is true when the latest review is an approve.
	Approved bool `json:"approved"`
	// LatestVerify is the latest verify_run per command.
	LatestVerify []LedgerRecord `json:"latest_verify"`
	// VerifyState is pass when every configured command's latest run passed, fail when any
	// did not, not_run when a configured command has no run, and not_configured when the
	// node has no verify commands.
	VerifyState string `json:"verify_state"`
	Overrides   int    `json:"overrides"`
	// TextStale lists the ids of ledger records saying this node's spec or contract must change
	// and has not since (the node's text disagrees with the design). Empty when in sync.
	TextStale []string `json:"text_stale"`
	// EdgeProofs is the latest edge_proof per dependent of this node (From).
	EdgeProofs []LedgerRecord `json:"edge_proofs"`
}

// LedgerSummaryFor computes the summary for a node.
func (idx *Index) LedgerSummaryFor(id NodeID) (LedgerSummary, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.ledgerSummaryLocked(id)
}

func (idx *Index) ledgerSummaryLocked(id NodeID) (LedgerSummary, error) {
	sum := LedgerSummary{NodeID: id, OpenFindings: []LedgerFindingView{}, OpenDecisions: []LedgerDecisionView{}, LatestVerify: []LedgerRecord{}, TextStale: []string{}, EdgeProofs: []LedgerRecord{}}
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return sum, err
	}
	status := map[string]string{}   // finding id -> latest status
	assignee := map[string]string{} // finding id -> latest assignee
	answered := map[string]string{} // decision id -> answer
	for _, r := range all {
		switch r.Kind {
		case LedgerFindingStatus:
			status[r.Ref] = r.Status
			assignee[r.Ref] = r.Assignee
		case LedgerDecisionAnswer:
			answered[r.Ref] = r.Answer
		}
	}
	latest := map[string]LedgerRecord{}
	edgeLatest := map[NodeID]LedgerRecord{}
	var commands []string
	for _, r := range all {
		switch effectiveKind(r) {
		case LedgerFinding:
			if r.NodeID != id {
				continue
			}
			cur := status[r.ID]
			if cur == "" {
				cur = FindingOpen
			}
			if findingIsOpen(cur) {
				r.Assignee = assignee[r.ID]
				sum.OpenFindings = append(sum.OpenFindings, LedgerFindingView{LedgerRecord: r, Current: cur})
			}
		case LedgerDecision:
			if _, done := answered[r.ID]; done {
				continue
			}
			named := r.NodeID == id
			for _, a := range r.Affects {
				named = named || a == id
			}
			if named {
				sum.OpenDecisions = append(sum.OpenDecisions, LedgerDecisionView{LedgerRecord: r})
			}
		case LedgerReview:
			if r.NodeID == id {
				rr := r
				sum.LatestReview = &rr
			}
		case LedgerVerifyRun:
			if r.NodeID == id {
				if _, seen := latest[r.Command]; !seen {
					commands = append(commands, r.Command)
				}
				latest[r.Command] = r
			}
		case LedgerOverride:
			if r.NodeID == id {
				sum.Overrides++
			}
		case LedgerEdgeProof:
			if r.To == id {
				edgeLatest[r.From] = r
			}
		}
	}
	if n := idx.Nodes[id]; n != nil {
		sum.TextStale = append(sum.TextStale, textStaleFrom(all, status, id, idx.textFingerprintLocked(n))...)
	}
	froms := make([]string, 0, len(edgeLatest))
	for f := range edgeLatest {
		froms = append(froms, string(f))
	}
	sort.Strings(froms)
	for _, f := range froms {
		sum.EdgeProofs = append(sum.EdgeProofs, edgeLatest[NodeID(f)])
	}
	sort.Strings(commands)
	for _, c := range commands {
		sum.LatestVerify = append(sum.LatestVerify, latest[c])
	}
	sum.Approved = sum.LatestReview != nil && sum.LatestReview.Verdict == VerdictApprove
	sum.VerifyState = CheckNotConfigured
	if n := idx.Nodes[id]; n != nil {
		sum.VerifyState = verifyStateFor(n.Verify, sum.LatestVerify)
	}
	return sum, nil
}

// verifyStateFor judges a verify command list against the latest recorded run per command:
// pass when every command's latest run passed, fail when any latest run did not, not_run when
// a command has no run, not_configured when there are no commands.
func verifyStateFor(cmds []string, latest []LedgerRecord) string {
	if len(cmds) == 0 {
		return CheckNotConfigured
	}
	by := map[string]LedgerRecord{}
	for _, r := range latest {
		by[r.Command] = r
	}
	state := CheckPass
	for _, c := range cmds {
		r, ok := by[c]
		switch {
		case !ok:
			if state == CheckPass {
				state = CheckNotRun
			}
		case r.Result != VerifyPassed:
			state = CheckFail
		}
	}
	return state
}

// ledgerBlockersLocked lists why node id may not be marked done, from its ledger. Empty
// means nothing in the ledger blocks it. Only blockers are listed: major and minor findings
// are shown but do not block.
func (idx *Index) ledgerBlockersLocked(id NodeID) ([]string, error) {
	return idx.ledgerBlockersForLocked(id, idx.Nodes[id])
}

// ledgerBlockersForLocked is ledgerBlockersLocked judged against n (the node as it would be
// after a pending update) rather than the stored node.
func (idx *Index) ledgerBlockersForLocked(id NodeID, n *Node) ([]string, error) {
	sum, err := idx.ledgerSummaryLocked(id)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range sum.OpenFindings {
		if f.Severity == SeverityBlocker {
			out = append(out, fmt.Sprintf("open blocker finding %s: %s", f.ID, firstLine(f.Text)))
		}
	}
	for _, d := range sum.OpenDecisions {
		out = append(out, fmt.Sprintf("unanswered decision %s: %s", d.ID, firstLine(d.Question)))
	}
	if n != nil {
		m := idx.activeMethodLocked()
		if reviewRequiredFor(m, n) || n.Risk == RiskHigh {
			if sum.LatestReview == nil || sum.LatestReview.Verdict != VerdictApprove {
				out = append(out, "review is required and the latest review is not an approve")
			}
		}
		if state := verifyStateFor(n.Verify, sum.LatestVerify); len(n.Verify) > 0 && state != CheckPass {
			out = append(out, fmt.Sprintf("verify evidence is %s (every verify command needs a passing verify_run; run run_verify)", state))
		}
	}
	return out, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 120 {
		s = s[:120] + "..."
	}
	return s
}

// ErrLedgerGate marks a done refused because of the ledger.
var ErrLedgerGate = errors.New("ledger gate")

// UpdateGated applies an update for a human caller (HTTP). A change of status to done from
// another status is judged against the node as it will be after the update (so a request that
// also edits verify, review or risk is checked against the new values): while the ledger holds
// blockers it fails with ErrLedgerGate unless override gives a reason. The override record is
// written only after the update succeeded, all under one lock. An update that leaves a done
// node done is never gated.
func (idx *Index) UpdateGated(id NodeID, in UpdateInput, override, by string) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if err := idx.reload(); err != nil {
		return err
	}
	var blockers []string
	if in.Status != nil && *in.Status == StatusDone {
		n := idx.Nodes[id]
		if n == nil {
			return fmt.Errorf("%w: %q", ErrNotFound, id)
		}
		if n.Status != StatusDone {
			next := *n
			if in.Risk != nil {
				next.Risk = *in.Risk
			}
			if in.Review != nil {
				next.Review = *in.Review
			}
			if in.Verify != nil {
				next.Verify = *in.Verify
			}
			var err error
			if blockers, err = idx.ledgerBlockersForLocked(id, &next); err != nil {
				return err
			}
			if len(blockers) > 0 && strings.TrimSpace(override) == "" {
				return fmt.Errorf("%w: node %q cannot be done: %s; pass override with a reason to record it and proceed", ErrLedgerGate, id, strings.Join(blockers, "; "))
			}
		}
	}
	if err := idx.updateLocked(id, in); err != nil {
		return err
	}
	if len(blockers) > 0 {
		if _, err := idx.appendLedgerLocked(LedgerRecord{Kind: LedgerOverride, NodeID: id, By: by, Reason: override, Text: strings.Join(blockers, "; ")}); err != nil {
			return fmt.Errorf("status was set but the override could not be recorded: %w", err)
		}
	}
	return nil
}

// RecordVerifyRun appends one verify_run record per command result in rep, so verify
// evidence outlives the call. by says who ran it. Commands that were not runnable are
// recorded as such, never as a pass. A report with no results records nothing.
func (idx *Index) RecordVerifyRun(rep VerifyReport, by string) ([]LedgerRecord, error) {
	var out []LedgerRecord
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for _, r := range rep.Results {
		state, why := observationState(r.Status, r.Reason)
		rec := LedgerRecord{Kind: LedgerObservation, Source: ObsVerify, Origin: OriginAmbit, State: state, Reason: why, NodeID: rep.NodeID, By: by, Command: r.Command, DurationMS: r.DurationMS, Fingerprint: rep.Fingerprint}
		idx.applyReportStamp(&rec, rep)
		rec, err := idx.appendLedgerLocked(rec)
		if err != nil {
			return out, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// FindLedger returns the record with the given id, or ErrNotFound.
func (idx *Index) FindLedger(id string) (LedgerRecord, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.findLedgerLocked(id)
}

func (idx *Index) findLedgerLocked(id string) (LedgerRecord, error) {
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return LedgerRecord{}, err
	}
	for _, r := range all {
		if r.ID == id {
			return r, nil
		}
	}
	return LedgerRecord{}, fmt.Errorf("%w: ledger record %q", ErrNotFound, id)
}

// OpenLedgerItems lists every open finding and unanswered decision in the project, oldest
// first, for the human inbox.
func (idx *Index) OpenLedgerItems() ([]LedgerFindingView, []LedgerDecisionView, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return nil, nil, err
	}
	status := map[string]string{}
	assignee := map[string]string{}
	answered := map[string]string{}
	for _, r := range all {
		switch r.Kind {
		case LedgerFindingStatus:
			status[r.Ref] = r.Status
			assignee[r.Ref] = r.Assignee
		case LedgerDecisionAnswer:
			answered[r.Ref] = r.Answer
		}
	}
	f, d := []LedgerFindingView{}, []LedgerDecisionView{}
	for _, r := range all {
		switch r.Kind {
		case LedgerFinding:
			if cur := status[r.ID]; findingIsOpen(cur) && idx.Nodes[r.NodeID] != nil {
				r.Assignee = assignee[r.ID]
				if cur == "" {
					cur = FindingOpen
				}
				f = append(f, LedgerFindingView{LedgerRecord: r, Current: cur})
			}
		case LedgerDecision:
			if _, ok := answered[r.ID]; !ok && (r.NodeID == "" || idx.Nodes[r.NodeID] != nil) {
				d = append(d, LedgerDecisionView{LedgerRecord: r})
			}
		}
	}
	return f, d, nil
}

// AgentClosedFinding is a finding an agent was handed and has since closed.
type AgentClosedFinding struct {
	Finding LedgerRecord `json:"finding"`
	// Closing is the finding_status record: its reason says what was done.
	Closing LedgerRecord `json:"closing"`
}

// AgentClosedFindings lists findings whose latest status is a close by the agent they were
// handed to, oldest close first, so the owner can see what was done.
func (idx *Index) AgentClosedFindings() ([]AgentClosedFinding, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return nil, err
	}
	findings := map[string]LedgerRecord{}
	latest := map[string]LedgerRecord{}
	for _, r := range all {
		switch r.Kind {
		case LedgerFinding:
			findings[r.ID] = r
		case LedgerFindingStatus:
			latest[r.Ref] = r
		}
	}
	out := []AgentClosedFinding{}
	for _, r := range all {
		if r.Kind != LedgerFindingStatus || latest[r.Ref].ID != r.ID || r.Assignee != AssigneeAgent || r.Status == FindingOpen {
			continue
		}
		if f, ok := findings[r.Ref]; ok && idx.Nodes[f.NodeID] != nil {
			out = append(out, AgentClosedFinding{Finding: f, Closing: r})
		}
	}
	return out, nil
}

// DoneBlockers lists, for every node awaiting review, why it cannot be marked done yet (the
// same reasons the done gate gives). A node with no entry would pass the gate. It lets a client
// show the gate's real answer instead of rebuilding it.
func (idx *Index) DoneBlockers() (map[NodeID][]string, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	out := map[NodeID][]string{}
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil || n.Status != StatusNeedsReview {
			continue
		}
		b, err := idx.ledgerBlockersLocked(id)
		if err != nil {
			return nil, err
		}
		if len(b) > 0 {
			out[id] = b
		}
	}
	return out, nil
}

// textFingerprintLocked hashes what a node's text says: its spec and its contracts (own and
// the relationships it is an endpoint of). It changes when either is edited.
func (idx *Index) textFingerprintLocked(n *Node) string {
	sum := sha256.Sum256([]byte(n.Spec + "\x00" + idx.contractFingerprint(n.ID, n.Contract)))
	return hex.EncodeToString(sum[:8])
}

// textStaleFrom lists the records that mark node id's text stale at fingerprint fp: text_sync
// findings still open and text_sync decision answers, recorded when the text was exactly fp.
func textStaleFrom(all []LedgerRecord, status map[string]string, id NodeID, fp string) []string {
	var out []string
	for _, r := range all {
		if !r.TextSync || r.TextHashes[id] == "" || r.TextHashes[id] != fp {
			continue
		}
		if r.Kind == LedgerFinding && (status[r.ID] == FindingResolved || status[r.ID] == FindingWaived) {
			continue
		}
		out = append(out, r.ID)
	}
	return out
}

// TextStaleAll returns, for every node whose text is stale, the ledger records saying so.
func (idx *Index) TextStaleAll() (map[NodeID][]string, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.textStaleAllLocked()
}

func (idx *Index) textStaleAllLocked() (map[NodeID][]string, error) {
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return nil, err
	}
	status := map[string]string{}
	for _, r := range all {
		if r.Kind == LedgerFindingStatus {
			status[r.Ref] = r.Status
		}
	}
	out := map[NodeID][]string{}
	for _, id := range idx.Order {
		if n := idx.Nodes[id]; n != nil {
			if ids := textStaleFrom(all, status, id, idx.textFingerprintLocked(n)); len(ids) > 0 {
				out[id] = ids
			}
		}
	}
	return out, nil
}

// RecordEdgeProof records that the dependent's verify commands ran against dep (a dependency
// of it): one edge_proof record with the combined result. A report with no results records
// nothing. The proof is about the edge, so a cross-node breakage shows on the edge, not on one node.
func (idx *Index) RecordEdgeProof(dep, dependent NodeID, rep VerifyReport, by string) (*LedgerRecord, error) {
	if len(rep.Results) == 0 {
		return nil, nil
	}
	// The worst result wins: failed, then timeout, then not_runnable, then passed.
	rank := map[string]int{VerifyPassed: 0, VerifyNotRunnable: 1, VerifyTimeout: 2, VerifyFailed: 3}
	result := VerifyPassed
	var cmds []string
	for _, r := range rep.Results {
		cmds = append(cmds, r.Command)
		if rank[r.Status] > rank[result] {
			result = r.Status
		}
	}
	status := result
	rec := LedgerRecord{Kind: LedgerObservation, Source: ObsEdge, Origin: OriginAmbit, NodeID: dep, From: dependent, To: dep, By: by, Command: strings.Join(cmds, "; "), Fingerprint: rep.Fingerprint}
	var why string
	for _, r := range rep.Results {
		if r.Status == status && r.Reason != "" {
			why = r.Reason
			break
		}
	}
	rec.State, rec.Reason = observationState(status, why)
	idx.mu.Lock()
	idx.applyReportStamp(&rec, rep)
	idx.mu.Unlock()
	out, err := idx.AppendLedger(rec)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DoneBlockersFor lists why node id cannot be marked done now (empty when nothing blocks it).
func (idx *Index) DoneBlockersFor(id NodeID) ([]string, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.Nodes[id] == nil {
		return nil, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	return idx.ledgerBlockersLocked(id)
}

// applyReportStamp stamps an observation of a verify report with the checkout as it was when
// the run started, and says so when the checkout changed while it ran. Call it with idx.mu held.
func (idx *Index) applyReportStamp(rec *LedgerRecord, rep VerifyReport) {
	idx.applyStamp(rec, rep.Dir, checkoutStamp{Commit: rep.Commit, Dirty: rep.Dirty, DiffHash: rep.DiffHash})
	if rep.ChangedDuringRun {
		rec.Dirty = true
		note := "the checkout changed while the command ran"
		if rec.Reason == "" {
			rec.Reason = note
		} else if !strings.Contains(rec.Reason, note) {
			rec.Reason += "; " + note
		}
	}
}
