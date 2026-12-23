package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/KoJaco/ambit/internal/core"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Ledger tools append immutable evidence records under .arch/ledger/. They are append-only
// and never change the model, so they are safe to give to subagents (unlike run_verify).

const ledgerGuidance = "Evidence is recorded in the committed ledger (.arch/ledger/) and shown to the human; ambit stores it and does not judge it. A node cannot be marked done while it has an open blocker finding or an unanswered decision, and a node that needs review needs an approve review first."

const (
	recordReviewDescription     = "Record the verdict of a review of a node (approve, changes or blocker) with the commit you reviewed and the ids of the findings it produced. Append-only. " + ledgerGuidance
	recordFindingDescription    = "Record a finding about a node: severity blocker (the node must not be done), major or minor, a location (path:line) and what is wrong. Returns its id. Append-only. " + ledgerGuidance
	resolveFindingDescription   = "Set a finding to resolved, waived (needs a reason), open again, or needs_owner (needs a reason: use it when a finding assigned to you is not yours to close; it leaves your list and goes to the owner, and still blocks done), by finding id. Append-only: a new status record is written; the finding itself is never edited. A finding the owner assigned to an agent (assignee agent) needs a reason saying what you did when you resolve it. " + ledgerGuidance
	recordDecisionDescription   = "Record an owner decision that is still open: the question and the nodes it affects. The affected nodes cannot be done until answer_decision answers it. Use this instead of leaving the question in chat. " + ledgerGuidance
	answerDecisionDescription   = "Answer an open decision by id (the owner's answer, and who gave it). " + ledgerGuidance
	recordChangeNoteDescription = "Record an out-of-scope change made for a node's sake (plumbing, manifests, route mounts, docs): the paths, why, and which nodes it serves, so it is not invisible. " + ledgerGuidance
	getLedgerDescription        = "Read the evidence ledger. With node_id: that node's records and summary (open findings, open decisions, latest review, latest verify result per command, verify_state) and attribution (the commits that carry the node's Ambit-Node trailer; worktree selects the checkout). Without: all records. Read-only."
)

type recordReviewIn struct {
	NodeID     string   `json:"node_id,omitempty" jsonschema:"the node reviewed (a node-scoped session defaults to its node)"`
	Verdict    string   `json:"verdict" jsonschema:"approve, changes or blocker"`
	Reviewer   string   `json:"reviewer" jsonschema:"who reviewed: a name or agent id"`
	Commit     string   `json:"commit,omitempty" jsonschema:"the git commit reviewed"`
	FindingIDs []string `json:"finding_ids,omitempty" jsonschema:"ids of findings this review recorded"`
}

type recordFindingIn struct {
	NodeID   string `json:"node_id,omitempty" jsonschema:"the node the finding is about (a node-scoped session defaults to its node)"`
	Severity string `json:"severity" jsonschema:"blocker, major or minor"`
	Text     string `json:"text" jsonschema:"what is wrong and why it matters"`
	Location string `json:"location,omitempty" jsonschema:"path:line, or a node or edge"`
	Commit   string `json:"commit,omitempty" jsonschema:"the git commit the finding is about"`
	By       string `json:"by,omitempty" jsonschema:"who found it"`
	TextSync bool   `json:"text_sync,omitempty" jsonschema:"true when the node's spec or contract must change to match this finding: the node is marked text_stale until its text changes or the finding is closed"`
}

type resolveFindingIn struct {
	FindingID string `json:"finding_id" jsonschema:"id of the finding"`
	Status    string `json:"status" jsonschema:"resolved, waived, open, or needs_owner (not yours to close: say why in reason; it goes to the owner)"`
	Reason    string `json:"reason,omitempty" jsonschema:"required when waived, and when resolving a finding assigned to an agent: what was done"`
	Commit    string `json:"commit,omitempty" jsonschema:"the commit that fixed it"`
	By        string `json:"by,omitempty" jsonschema:"who changed the status"`
}

type recordDecisionIn struct {
	Question string   `json:"question" jsonschema:"the decision the owner must make"`
	Affects  []string `json:"affects,omitempty" jsonschema:"node ids that cannot be done until it is answered"`
	NodeID   string   `json:"node_id,omitempty" jsonschema:"the node the decision is mainly about"`
	By       string   `json:"by,omitempty" jsonschema:"who raised it"`
}

type answerDecisionIn struct {
	DecisionID string `json:"decision_id" jsonschema:"id of the decision"`
	Answer     string `json:"answer" jsonschema:"the owner's answer"`
	By         string `json:"by" jsonschema:"who answered"`
	TextSync   bool   `json:"text_sync,omitempty" jsonschema:"true when the answer changes what a node's spec or contract should say (the decision's nodes become text_stale until their text changes)"`
}

type recordChangeNoteIn struct {
	Paths  []string `json:"paths" jsonschema:"repo-relative files changed outside any node scope"`
	Reason string   `json:"reason" jsonschema:"why the change was needed"`
	Serves []string `json:"serves,omitempty" jsonschema:"node ids the change is for (a node-scoped session defaults to its node)"`
	By     string   `json:"by,omitempty" jsonschema:"who made it"`
	Commit string   `json:"commit,omitempty" jsonschema:"the commit"`
}

type getLedgerIn struct {
	NodeID   string `json:"node_id,omitempty" jsonschema:"limit to one node (or _project for project-wide records)"`
	Worktree string `json:"worktree,omitempty" jsonschema:"with node_id: the git worktree to find the node's commits in; omit for the main checkout"`
}

type ledgerRecordOut struct {
	Record core.LedgerRecord `json:"record"`
}

type getLedgerOut struct {
	Records []core.LedgerRecord `json:"records"`
	Summary *core.LedgerSummary `json:"summary,omitempty"`
	// Attribution lists the commits that carry this node's Ambit-Node trailer (with node_id).
	Attribution *core.Attribution `json:"attribution,omitempty"`
}

func toIDs(in []string) []core.NodeID {
	out := make([]core.NodeID, len(in))
	for i, s := range in {
		out[i] = core.NodeID(s)
	}
	return out
}

func (e *toolEnv) appendOut(r core.LedgerRecord) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	// The session says who wrote the record; `by` stays the free-text name the caller gave.
	if r.Actor == "" {
		r.Actor = e.sessionActor()
	}
	if r.Role == "" {
		r.Role = e.sessionRole()
	}
	rec, err := e.idx.AppendLedger(r)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	return nil, ledgerRecordOut{Record: rec}, nil
}

func (e *toolEnv) handleRecordReview(_ context.Context, _ *sdkmcp.CallToolRequest, in recordReviewIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	in.NodeID = node
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerReview, NodeID: core.NodeID(in.NodeID), Verdict: in.Verdict, By: in.Reviewer, Commit: in.Commit, FindingIDs: in.FindingIDs})
}

func (e *toolEnv) handleRecordFinding(_ context.Context, _ *sdkmcp.CallToolRequest, in recordFindingIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	in.NodeID = node
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: core.NodeID(in.NodeID), Severity: in.Severity, Text: in.Text, Location: in.Location, Commit: in.Commit, By: in.By, TextSync: in.TextSync})
}

func (e *toolEnv) handleResolveFinding(_ context.Context, _ *sdkmcp.CallToolRequest, in resolveFindingIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	rec, err := e.idx.FindLedger(in.FindingID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	if rec.Kind != core.LedgerFinding {
		return nil, ledgerRecordOut{}, fmt.Errorf("%q is a %s record, not a finding", in.FindingID, rec.Kind)
	}
	if _, err := e.nodeOr(string(rec.NodeID)); err != nil {
		return nil, ledgerRecordOut{}, err
	}
	assignee := ""
	sum, err := e.idx.LedgerSummaryFor(rec.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	for _, f := range sum.OpenFindings {
		if f.ID == in.FindingID {
			assignee = f.Assignee
		}
	}
	// A close keeps the mark so the owner is told; re-opening keeps the finding assigned.
	if assignee == core.AssigneeAgent && in.Status != core.FindingOpen && strings.TrimSpace(in.Reason) == "" {
		return nil, ledgerRecordOut{}, fmt.Errorf("finding %q was assigned to you: give a reason saying what you did", in.FindingID)
	}
	if sum2, err := e.idx.LedgerSummaryFor(rec.NodeID); err == nil {
		for _, f := range sum2.OpenFindings {
			if f.ID == in.FindingID && f.Current == core.FindingNeedsOwner && in.Status != core.FindingOpen && strings.TrimSpace(in.Reason) == "" {
				return nil, ledgerRecordOut{}, fmt.Errorf("finding %q was sent to the owner: give a reason saying what changed", in.FindingID)
			}
		}
	}
	if in.Status == core.FindingNeedsOwner {
		assignee = "" // it leaves the agent's list
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerFindingStatus, NodeID: rec.NodeID, Ref: in.FindingID, Status: in.Status, Assignee: assignee, Reason: in.Reason, Commit: in.Commit, By: in.By})
}

func (e *toolEnv) handleRecordDecision(_ context.Context, _ *sdkmcp.CallToolRequest, in recordDecisionIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	in.NodeID = node
	if e.scoped() {
		if in.Affects, err = e.onlyOwnNode(in.Affects); err != nil {
			return nil, ledgerRecordOut{}, err
		}
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerDecision, NodeID: core.NodeID(in.NodeID), Question: in.Question, Affects: toIDs(in.Affects), By: in.By})
}

func (e *toolEnv) handleAnswerDecision(_ context.Context, _ *sdkmcp.CallToolRequest, in answerDecisionIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	rec, err := e.idx.FindLedger(in.DecisionID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	if rec.Kind != core.LedgerDecision {
		return nil, ledgerRecordOut{}, fmt.Errorf("%q is a %s record, not a decision", in.DecisionID, rec.Kind)
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerDecisionAnswer, NodeID: rec.NodeID, Ref: in.DecisionID, Answer: in.Answer, By: in.By, TextSync: in.TextSync})
}

func (e *toolEnv) handleRecordChangeNote(_ context.Context, _ *sdkmcp.CallToolRequest, in recordChangeNoteIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	var err error
	if in.Serves, err = e.onlyOwnNode(in.Serves); err != nil {
		return nil, ledgerRecordOut{}, err
	}
	serves := toIDs(in.Serves)
	var node core.NodeID
	if len(serves) > 0 {
		node = serves[0]
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerChangeNote, NodeID: node, Paths: in.Paths, Reason: in.Reason, Serves: serves, By: in.By, Commit: in.Commit})
}

func (e *toolEnv) handleGetLedger(_ context.Context, _ *sdkmcp.CallToolRequest, in getLedgerIn) (*sdkmcp.CallToolResult, getLedgerOut, error) {
	recs, err := e.idx.ReadLedger(core.NodeID(in.NodeID))
	if err != nil {
		return nil, getLedgerOut{}, err
	}
	out := getLedgerOut{Records: recs}
	if in.NodeID != "" && in.NodeID != core.LedgerProject {
		sum, err := e.idx.LedgerSummaryFor(core.NodeID(in.NodeID))
		if err != nil {
			return nil, getLedgerOut{}, err
		}
		out.Summary = &sum
		out.Attribution = e.attribution(core.NodeID(in.NodeID), in.Worktree)
	}
	return nil, out, nil
}

// attribution lists the node's commits, or nil when the checkout is not a git repository.
func (e *toolEnv) attribution(id core.NodeID, worktree string) *core.Attribution {
	dir, err := core.CheckoutDir(e.dir, worktree)
	if err != nil {
		return nil
	}
	att, err := e.idx.NodeAttribution(dir, id, "")
	if err != nil {
		return nil
	}
	return &att
}

const getNodeRoundDescription = "One call for a work round on a node, instead of four: its brief, what the ledger says (open findings and decisions, latest review, verify state, text_stale, edge proofs), why done would be refused (done_blockers), and its build state (class, blocked_by, blocks_count). Read-only. " + ledgerGuidance

type nodeRoundOut struct {
	Brief        string             `json:"brief"`
	Ledger       core.LedgerSummary `json:"ledger"`
	DoneBlockers []string           `json:"done_blockers"`
	Class        string             `json:"class,omitempty"`
	BlockedBy    []core.NodeID      `json:"blocked_by,omitempty"`
	BlocksCount  int                `json:"blocks_count"`
	Ready        bool               `json:"ready"`
	// Attribution lists the commits carrying this node's Ambit-Node trailer.
	Attribution *core.Attribution `json:"attribution,omitempty"`
}

func (e *toolEnv) handleGetNodeRound(_ context.Context, _ *sdkmcp.CallToolRequest, in nodeCheckIn) (*sdkmcp.CallToolResult, nodeRoundOut, error) {
	id := core.NodeID(in.NodeID)
	brief, err := e.idx.Brief(id)
	if err != nil {
		return nil, nodeRoundOut{}, err
	}
	sum, err := e.idx.LedgerSummaryFor(id)
	if err != nil {
		return nil, nodeRoundOut{}, err
	}
	blockers, err := e.idx.DoneBlockersFor(id)
	if err != nil {
		return nil, nodeRoundOut{}, err
	}
	out := nodeRoundOut{Brief: brief, Ledger: sum, DoneBlockers: blockers, Attribution: e.attribution(id, in.Worktree)}
	if out.DoneBlockers == nil {
		out.DoneBlockers = []string{}
	}
	if order, err := core.BuildOrder(e.idx, ""); err == nil {
		for _, it := range order.Order {
			if it.ID == id {
				out.Class, out.BlockedBy, out.BlocksCount = it.Class, it.BlockedBy, it.BlocksCount
			}
		}
		for _, r := range order.ReadyNow {
			out.Ready = out.Ready || r == id
		}
	}
	return nil, out, nil
}

func registerLedgerTools(srv *sdkmcp.Server, env *toolEnv) {
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_review", Description: recordReviewDescription}, env.handleRecordReview)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_finding", Description: recordFindingDescription}, env.handleRecordFinding)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "resolve_finding", Description: resolveFindingDescription}, env.handleResolveFinding)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_decision", Description: recordDecisionDescription}, env.handleRecordDecision)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "answer_decision", Description: answerDecisionDescription}, env.handleAnswerDecision)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_change_note", Description: recordChangeNoteDescription}, env.handleRecordChangeNote)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "get_node_round", Annotations: readOnly, Description: getNodeRoundDescription}, env.handleGetNodeRound)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "get_ledger", Annotations: readOnly, Description: getLedgerDescription}, env.handleGetLedger)
}
