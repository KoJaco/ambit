package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/KoJaco/ambit/internal/core"
)

const getReadinessDescription = "What the ledger says about a node right now, as evidence lines with no overall verdict. Each line is one thing that was observed (scope, deliverables, drift, each verify command, each dependent's verify run against this node, review, open findings and decisions, text sync, the latest claim and merge) with its state (pass, fail, not_configured, not_runnable, or missing when nobody recorded it), who recorded it, at which commit, whether files in the node's scope changed since that commit (stale, with the paths; whitespace-only edits do not count) and whether a reader acknowledged the staleness. unmet lists, as sentences, the lines that are missing, failed, could not run or are stale and not acknowledged. done_blockers is why update_node_status would refuse done now (stale evidence never blocks); may_set is the completion policy's advice for what to set when you finish (finish_status needs_review or done, partial when milestones are open). It runs nothing and records nothing: to create evidence call run_verify, check_dependents, check_deliverables or post it with `ambit ledger observe`, then read this again. Readiness is evidence for the architect, not approval. Pass worktree if you work in a git worktree, and base for the ref your branch started from (default: the merge-base with main or master). " + ledgerGuidance

type getReadinessIn struct {
	NodeID   string `json:"node_id" jsonschema:"the node to read"`
	Worktree string `json:"worktree,omitempty" jsonschema:"path of the git worktree you work in; omit when you work in the main checkout"`
	Base     string `json:"base,omitempty" jsonschema:"git ref your branch started from; default is the merge-base with main or master"`
}

func (e *toolEnv) handleGetReadiness(_ context.Context, _ *sdkmcp.CallToolRequest, in getReadinessIn) (*sdkmcp.CallToolResult, core.Readiness, error) {
	rd, err := e.idx.Readiness(core.ReadinessOptions{Root: e.dir, FilesDir: in.Worktree, NodeID: core.NodeID(in.NodeID), Base: in.Base})
	if err != nil {
		return nil, core.Readiness{}, err
	}
	return nil, rd, nil
}
