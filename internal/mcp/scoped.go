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

// registerScopedTools adds the tools only a node-scoped (or any) session writes records with.
func registerEvidenceTools(srv *sdkmcp.Server, env *toolEnv) {
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_claim", Description: recordClaimDescription}, env.handleRecordClaim)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_observation", Description: recordObservationDescription}, env.handleRecordObservation)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "record_report", Description: recordReportDescription}, env.handleRecordReport)
	if env.role == RoleArchitect && !env.scoped() {
		sdkmcp.AddTool(srv, &sdkmcp.Tool{Name: "promote_record", Description: promoteRecordDescription}, env.handlePromoteRecord)
	}
}
