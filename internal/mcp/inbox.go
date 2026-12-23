package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/KoJaco/ambit/internal/core"
)

const listInboxDescription = "List what is waiting on someone, most blocking first: findings (assignee human, or agent when the owner handed it to an agent), owner questions (findings an agent sent back with needs_owner and its reason), unanswered decisions, text drift between a spec and a recorded finding, nodes awaiting review (with why done would be refused), uncleared human gates and pending proposals. Each row has kind, key, node_id, node_name, assignee, blocks_count (unfinished nodes waiting on it), at and text; the payload fields depend on kind. Pass assignee agent to see only the findings handed to you (then fix one and call resolve_finding, or send it back with status needs_owner and a reason), or node_id to see one node's rows. It is the same list the UI inbox shows. Read-only."

type listInboxIn struct {
	Assignee string `json:"assignee,omitempty" jsonschema:"human or agent; omit for every row"`
	NodeID   string `json:"node_id,omitempty" jsonschema:"only rows that name this node"`
}

type listInboxOut struct {
	Rows []core.InboxRow `json:"rows"`
}

func (e *toolEnv) handleListInbox(_ context.Context, _ *sdkmcp.CallToolRequest, in listInboxIn) (*sdkmcp.CallToolResult, listInboxOut, error) {
	rows, err := e.idx.Inbox(core.InboxOptions{Assignee: in.Assignee, NodeID: core.NodeID(in.NodeID)})
	if err != nil {
		return nil, listInboxOut{}, err
	}
	return nil, listInboxOut{Rows: rows}, nil
}
