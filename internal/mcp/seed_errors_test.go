package mcp

import (
	"context"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func seedErr(t *testing.T, node map[string]any) string {
	t.Helper()
	s, _, _ := planSession(t)
	res, err := s.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "seed_model", Arguments: map[string]any{"transcript": "t", "nodes": []any{node}}})
	if err != nil || !res.IsError {
		t.Fatalf("want tool error, got %v %+v", err, res)
	}
	return res.Content[0].(*sdkmcp.TextContent).Text
}

func TestSeedModelStatusAndRelationshipIDErrorsSayWhatToDo(t *testing.T) {
	if got := seedErr(t, map[string]any{"name": "X", "type": "service", "status": "done"}); !strings.Contains(got, "update_node_status") {
		t.Fatalf("status error: %s", got)
	}
	if got := seedErr(t, map[string]any{"name": "X", "type": "service", "relationship_id": "nope"}); !strings.Contains(got, "set_relationship") {
		t.Fatalf("relationship_id error: %s", got)
	}
}
