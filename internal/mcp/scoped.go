package mcp

import (
	"context"
	"fmt"

	"github.com/KoJaco/ambit/internal/core"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A node-scoped session (`ambit mcp --node ID`) is one a subagent gets for the node it builds
// or reviews. It reads the whole model but can write records only about that node, and it
// cannot change the model. The scope is a label the harness sets, not authentication (0018).

const (
	recordClaimDescription       = "Record a claim about your node: a self-report such as 'deliverable X exists', with the exact repo paths it names and the commit. Ambit checks the named paths against the checkout and shows the claim beside what was observed; it does not accept it as proof. Append-only. " + ledgerGuidance
	recordObservationDescription = "Record a mechanical fact you observed about your node (source verify, scope, deliverables, drift or repo; state pass, fail, not_configured or not_runnable with a reason; the command and the commit it was taken at). It is stamped as self-reported: readiness shows it, but the architect done policy only counts it when an ambit-run check (run_verify, ambit ledger observe) or CI record agrees at the same commit. Append-only. " + ledgerGuidance
	recordReportDescription      = "Hand back a document you cannot write as a file (a spike's findings, a design note): a title and a markdown body (up to 64 KB) for your node. The architect or a human promotes it to one of the node's deliverable paths. Append-only. " + ledgerGuidance
	promoteRecordDescription     = "Write a report record's body to a file at one of its node's declared deliverable paths and record the promotion (architect sessions only). Refuses a path outside the node's deliverables, one that leaves the repository, and a file that already exists with different content. An identical file is left alone."
)

type recordClaimIn struct {
	NodeID    string   `json:"node_id,omitempty" jsonschema:"the node (defaults to your node)"`
	Text      string   `json:"text" jsonschema:"what you claim, for example 'the signing helper exists and is exported'"`
	Paths     []string `json:"paths,omitempty" jsonschema:"exact repo-relative files the claim is about; ambit checks they exist"`
	Commit    string   `json:"commit,omitempty" jsonschema:"the git commit the claim is about"`
	Milestone string   `json:"milestone,omitempty" jsonschema:"the node milestone it covers"`
}

type recordObservationIn struct {
	NodeID    string `json:"node_id,omitempty" jsonschema:"the node (defaults to your node)"`
	Source    string `json:"source" jsonschema:"verify, scope, deliverables, drift or repo"`
	State     string `json:"state" jsonschema:"pass, fail, not_configured or not_runnable"`
	Command   string `json:"command,omitempty" jsonschema:"the command or check that was run (required for verify and repo unless not_configured)"`
	Reason    string `json:"reason,omitempty" jsonschema:"why, when the state is not a plain pass (required for not_runnable)"`
	Commit    string `json:"commit" jsonschema:"the git commit the observation was taken at"`
	Artifact  string `json:"artifact,omitempty" jsonschema:"where the evidence lives: a log, a run id, a file hash"`
	Milestone string `json:"milestone,omitempty" jsonschema:"the node milestone it covers"`
}

type recordReportIn struct {
	NodeID    string `json:"node_id,omitempty" jsonschema:"the node (defaults to your node)"`
	Title     string `json:"title" jsonschema:"a short title"`
	Text      string `json:"text" jsonschema:"the markdown body, up to 64 KB"`
	Milestone string `json:"milestone,omitempty" jsonschema:"the node milestone it covers"`
}

type promoteRecordIn struct {
	RecordID string `json:"record_id" jsonschema:"id of the report record"`
	Path     string `json:"path" jsonschema:"repo-relative file path: a deliverable of the report's node, or under one"`
}

// scoped reports whether the session is confined to one node.
func (e *toolEnv) scoped() bool { return e.node != "" }

// nodeOr resolves the node a write is about. An unscoped session uses what it was given; a
// scoped one defaults to its node and refuses any other.
func (e *toolEnv) nodeOr(id string) (string, error) {
	if !e.scoped() {
		return id, nil
	}
	if id == "" || id == e.node {
		return e.node, nil
	}
	return "", fmt.Errorf("this session is confined to node %q and cannot write about %q: use a change request to ask another node for something", e.node, id)
}

// onlyOwnNode checks every id in a list (serves, affects) when the session is scoped.
func (e *toolEnv) onlyOwnNode(ids []string) ([]string, error) {
	if !e.scoped() {
		return ids, nil
	}
	if len(ids) == 0 {
		return []string{e.node}, nil
	}
	for _, id := range ids {
		if id != e.node {
			return nil, fmt.Errorf("this session is confined to node %q and cannot write about %q", e.node, id)
		}
	}
	return ids, nil
}

func (e *toolEnv) handleRecordClaim(_ context.Context, _ *sdkmcp.CallToolRequest, in recordClaimIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerClaim, NodeID: core.NodeID(node), Text: in.Text, Paths: in.Paths, Commit: in.Commit, Milestone: in.Milestone})
}

func (e *toolEnv) handleRecordObservation(_ context.Context, _ *sdkmcp.CallToolRequest, in recordObservationIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	if in.Source == core.ObsEdge {
		return nil, ledgerRecordOut{}, fmt.Errorf("edge observations are written by ambit (check_dependents), not posted")
	}
	if in.Commit == "" {
		return nil, ledgerRecordOut{}, fmt.Errorf("an observation must name the commit it was taken at")
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerObservation, NodeID: core.NodeID(node), Source: in.Source, State: in.State, Command: in.Command, Reason: in.Reason, Commit: in.Commit, Artifact: in.Artifact, Milestone: in.Milestone, Origin: core.OriginAgent})
}

func (e *toolEnv) handleRecordReport(_ context.Context, _ *sdkmcp.CallToolRequest, in recordReportIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerReport, NodeID: core.NodeID(node), Title: in.Title, Text: in.Text, Milestone: in.Milestone})
}

func (e *toolEnv) handlePromoteRecord(_ context.Context, _ *sdkmcp.CallToolRequest, in promoteRecordIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	rec, err := e.idx.PromoteReport(core.PromoteOptions{ReportID: in.RecordID, Path: in.Path, By: e.sessionActor(), Actor: e.sessionActor(), Role: e.sessionRole()})
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	return nil, ledgerRecordOut{Record: rec}, nil
}

const (
	fileChangeRequestDescription    = "Ask another node for a change you need (a one-line edit in a caller, a method on its type, a shared file). Say what and, if you know them, which paths. The request shows in the target's brief and the inbox; it is advisory unless you set blocks_source, which makes your readiness show an unmet line until it is done or declined. A node-scoped session files only as its own node. Append-only. " + ledgerGuidance
	resolveChangeRequestDescription = "Move a change request on: accepted or declined (needs a reason) by an architect session, done (with the commit that made the change) by the node asked or the architect. Declined and done are final. Append-only. " + ledgerGuidance
)

const confirmContractDescription = "Say the code at a commit implements your node's contract as it reads now. Ambit stamps the contract's hash; editing the contract afterwards makes it intended again, and a change to files in your scope after the commit makes it stale (a warning, never a gate). Until confirmed, the brief labels the contract 'intended, not yet in code'. Append-only. " + ledgerGuidance

type confirmContractIn struct {
	NodeID string `json:"node_id,omitempty" jsonschema:"the node (defaults to your node)"`
	Commit string `json:"commit" jsonschema:"the git commit whose code implements the contract"`
}

func (e *toolEnv) handleConfirmContract(_ context.Context, _ *sdkmcp.CallToolRequest, in confirmContractIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	node, err := e.nodeOr(in.NodeID)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerContractConfirm, NodeID: core.NodeID(node), Commit: in.Commit})
}

type fileChangeRequestIn struct {
	From         string   `json:"from_node,omitempty" jsonschema:"the node asking (a node-scoped session defaults to its node)"`
	To           string   `json:"to_node" jsonschema:"the node you need a change from"`
	Text         string   `json:"text" jsonschema:"what you need and why"`
	Paths        []string `json:"paths,omitempty" jsonschema:"repo-relative files the change touches"`
	BlocksSource bool     `json:"blocks_source,omitempty" jsonschema:"your node cannot finish until this is done or declined"`
}

type resolveChangeRequestIn struct {
	RequestID string `json:"request_id" jsonschema:"id of the change_request record"`
	Status    string `json:"status" jsonschema:"accepted, declined or done"`
	Reason    string `json:"reason,omitempty" jsonschema:"required when declining"`
	Commit    string `json:"commit,omitempty" jsonschema:"the commit that made the change (done)"`
}

func (e *toolEnv) handleFileChangeRequest(_ context.Context, _ *sdkmcp.CallToolRequest, in fileChangeRequestIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	from, err := e.nodeOr(in.From)
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	if from == "" {
		return nil, ledgerRecordOut{}, fmt.Errorf("from_node is required")
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerChangeRequest, From: core.NodeID(from), To: core.NodeID(in.To), Text: in.Text, Paths: in.Paths, BlocksSource: in.BlocksSource})
}

func (e *toolEnv) handleResolveChangeRequest(_ context.Context, _ *sdkmcp.CallToolRequest, in resolveChangeRequestIn) (*sdkmcp.CallToolResult, ledgerRecordOut, error) {
	all, err := e.idx.Requests()
	if err != nil {
		return nil, ledgerRecordOut{}, err
	}
	var req *core.RequestView
	for i := range all {
		if all[i].ID == in.RequestID {
			req = &all[i]
		}
	}
	if req == nil {
		return nil, ledgerRecordOut{}, fmt.Errorf("%q is not a change request", in.RequestID)
	}
	switch in.Status {
	case core.RequestAccepted, core.RequestDeclined:
		if e.scoped() || e.role != RoleArchitect {
			return nil, ledgerRecordOut{}, fmt.Errorf("only an architect session (or a human in the UI) accepts or declines a change request")
		}
	case core.RequestDone:
		if e.scoped() && string(req.To) != e.node {
			return nil, ledgerRecordOut{}, fmt.Errorf("this session is confined to node %q: only the node asked (%s) marks a request done", e.node, req.To)
		}
	}
	return e.appendOut(core.LedgerRecord{Kind: core.LedgerRequestStatus, Ref: in.RequestID, Status: in.Status, Reason: in.Reason, Commit: in.Commit})
}

// registerScopedTools adds the tools only a node-scoped (or any) session writes records with.
func registerEvidenceTools(srv *sdkmcp.Server, env *toolEnv) {
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_claim", Description: recordClaimDescription}, env.handleRecordClaim)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_observation", Description: recordObservationDescription}, env.handleRecordObservation)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_report", Description: recordReportDescription}, env.handleRecordReport)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "confirm_contract", Description: confirmContractDescription}, env.handleConfirmContract)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "file_change_request", Description: fileChangeRequestDescription}, env.handleFileChangeRequest)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "resolve_change_request", Description: resolveChangeRequestDescription}, env.handleResolveChangeRequest)
	if env.role == RoleArchitect && !env.scoped() {
		sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "promote_record", Description: promoteRecordDescription}, env.handlePromoteRecord)
	}
}
