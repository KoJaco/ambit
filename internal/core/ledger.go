package core

import (
	"crypto/rand"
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
const LedgerSchema = 1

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
)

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
	// finding_status: open, resolved or waived.
	Status string `json:"status,omitempty"`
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
}

var ledgerKindOK = map[LedgerKind]bool{
	LedgerReview: true, LedgerFinding: true, LedgerFindingStatus: true, LedgerVerifyRun: true,
	LedgerDecision: true, LedgerDecisionAnswer: true, LedgerChangeNote: true, LedgerOverride: true,
}

var ledgerIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)

func (idx *Index) ledgerDir() string { return filepath.Join(idx.arch(), "ledger") }

func ledgerTarget(n NodeID) string {
	if n == "" {
		return LedgerProject
	}
	return string(n)
}

// AppendLedger validates a record, assigns its id and time, and writes it as a new file. It
// never overwrites. A node id must exist (a record for a deleted node stays readable on disk
// but cannot be added).
func (idx *Index) AppendLedger(r LedgerRecord) (LedgerRecord, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.appendLedgerLocked(r)
}

func (idx *Index) appendLedgerLocked(r LedgerRecord) (LedgerRecord, error) {
	if !ledgerKindOK[r.Kind] {
		return r, fmt.Errorf("%w: unknown kind %q", ErrLedger, r.Kind)
	}
	if r.NodeID != "" {
		if !ledgerIDPattern.MatchString(string(r.NodeID)) || idx.Nodes[r.NodeID] == nil {
			return r, fmt.Errorf("%w: %w: node %q", ErrLedger, ErrNotFound, r.NodeID)
		}
	}
	for _, a := range append(append([]NodeID{}, r.Affects...), r.Serves...) {
		if idx.Nodes[a] == nil {
			return r, fmt.Errorf("%w: %w: node %q", ErrLedger, ErrNotFound, a)
		}
	}
	if err := validateLedger(r); err != nil {
		return r, err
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
		if r.Status != FindingOpen && r.Status != FindingResolved && r.Status != FindingWaived {
			return bad("finding_status status must be open, resolved or waived")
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
	var dirs []string
	if node != "" {
		if !ledgerIDPattern.MatchString(string(node)) && string(node) != LedgerProject {
			return nil, fmt.Errorf("%w: bad node id %q", ErrLedger, node)
		}
		dirs = []string{filepath.Join(root, string(node))}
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
		files, err := os.ReadDir(d)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(d, f.Name()))
			if err != nil {
				continue
			}
			var r LedgerRecord
			if json.Unmarshal(data, &r) != nil || r.ID == "" || !ledgerKindOK[r.Kind] {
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
}

// LedgerSummaryFor computes the summary for a node.
func (idx *Index) LedgerSummaryFor(id NodeID) (LedgerSummary, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.ledgerSummaryLocked(id)
}

func (idx *Index) ledgerSummaryLocked(id NodeID) (LedgerSummary, error) {
	sum := LedgerSummary{NodeID: id, OpenFindings: []LedgerFindingView{}, OpenDecisions: []LedgerDecisionView{}, LatestVerify: []LedgerRecord{}}
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return sum, err
	}
	status := map[string]string{}   // finding id -> latest status
	answered := map[string]string{} // decision id -> answer
	for _, r := range all {
		switch r.Kind {
		case LedgerFindingStatus:
			status[r.Ref] = r.Status
		case LedgerDecisionAnswer:
			answered[r.Ref] = r.Answer
		}
	}
	latest := map[string]LedgerRecord{}
	var commands []string
	for _, r := range all {
		switch r.Kind {
		case LedgerFinding:
			if r.NodeID != id {
				continue
			}
			cur := status[r.ID]
			if cur == "" {
				cur = FindingOpen
			}
			if cur == FindingOpen {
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
		}
	}
	sort.Strings(commands)
	for _, c := range commands {
		sum.LatestVerify = append(sum.LatestVerify, latest[c])
	}
	sum.Approved = sum.LatestReview != nil && sum.LatestReview.Verdict == VerdictApprove
	sum.VerifyState = CheckNotConfigured
	if n := idx.Nodes[id]; n != nil && len(n.Verify) > 0 {
		sum.VerifyState = CheckPass
		for _, c := range n.Verify {
			r, ok := latest[c]
			switch {
			case !ok:
				if sum.VerifyState == CheckPass {
					sum.VerifyState = CheckNotRun
				}
			case r.Result != VerifyPassed:
				sum.VerifyState = CheckFail
			}
		}
	}
	return sum, nil
}

// ledgerBlockersLocked lists why node id may not be marked done, from its ledger. Empty
// means nothing in the ledger blocks it. Only blockers are listed: major and minor findings
// are shown but do not block.
func (idx *Index) ledgerBlockersLocked(id NodeID) ([]string, error) {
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
	n := idx.Nodes[id]
	if n != nil {
		m := idx.activeMethodLocked()
		if reviewRequiredFor(m, n) || n.Risk == RiskHigh {
			if sum.LatestReview == nil || sum.LatestReview.Verdict != VerdictApprove {
				out = append(out, "review is required and the latest review is not an approve")
			}
		}
		if len(n.Verify) > 0 && sum.VerifyState != CheckPass {
			out = append(out, fmt.Sprintf("verify evidence is %s (every verify command needs a passing verify_run)", sum.VerifyState))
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

// LedgerGate is the human completion check: it returns ErrLedgerGate when the ledger blocks
// marking id done, unless override names a reason, in which case an override record is
// written first (the bypass is itself evidence) and nil is returned.
func (idx *Index) LedgerGate(id NodeID, override, by string) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.ledgerGateLocked(id, override, by)
}

func (idx *Index) ledgerGateLocked(id NodeID, override, by string) error {
	if idx.Nodes[id] == nil {
		return fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	blockers, err := idx.ledgerBlockersLocked(id)
	if err != nil || len(blockers) == 0 {
		return err
	}
	if strings.TrimSpace(override) == "" {
		return fmt.Errorf("%w: node %q cannot be done: %s; pass override with a reason to record it and proceed", ErrLedgerGate, id, strings.Join(blockers, "; "))
	}
	_, err = idx.appendLedgerLocked(LedgerRecord{Kind: LedgerOverride, NodeID: id, By: by, Reason: override, Text: strings.Join(blockers, "; ")})
	return err
}

// SetStatusWithLedger sets a status for a human caller. Moving to done goes through
// LedgerGate; other statuses pass through.
func (idx *Index) SetStatusWithLedger(id NodeID, status Status, override, by string) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if err := idx.reload(); err != nil {
		return err
	}
	if status == StatusDone {
		if err := idx.ledgerGateLocked(id, override, by); err != nil {
			return err
		}
	}
	return idx.updateLocked(id, UpdateInput{Status: &status})
}

// RecordVerifyRun appends one verify_run record per command result in rep, so verify
// evidence outlives the call. by says who ran it. Commands that were not runnable are
// recorded as such, never as a pass. A report with no results records nothing.
func (idx *Index) RecordVerifyRun(rep VerifyReport, by string) ([]LedgerRecord, error) {
	commit, _ := revParseHead(rep.Dir)
	var out []LedgerRecord
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for _, r := range rep.Results {
		rec, err := idx.appendLedgerLocked(LedgerRecord{Kind: LedgerVerifyRun, NodeID: rep.NodeID, By: by, Commit: commit, Command: r.Command, Result: r.Status, DurationMS: r.DurationMS})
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
	answered := map[string]string{}
	for _, r := range all {
		switch r.Kind {
		case LedgerFindingStatus:
			status[r.Ref] = r.Status
		case LedgerDecisionAnswer:
			answered[r.Ref] = r.Answer
		}
	}
	f, d := []LedgerFindingView{}, []LedgerDecisionView{}
	for _, r := range all {
		switch r.Kind {
		case LedgerFinding:
			if cur := status[r.ID]; cur == "" || cur == FindingOpen {
				f = append(f, LedgerFindingView{LedgerRecord: r, Current: FindingOpen})
			}
		case LedgerDecision:
			if _, ok := answered[r.ID]; !ok {
				d = append(d, LedgerDecisionView{LedgerRecord: r})
			}
		}
	}
	return f, d, nil
}
