package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/KoJaco/ambit/internal/core"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func firstNode(t *testing.T, idx *core.Index) core.NodeID {
	t.Helper()
	if _, err := idx.Create(core.CreateInput{ID: "ledger-n", Name: "Ledger N", Type: "service"}); err != nil {
		t.Fatal(err)
	}
	return "ledger-n"
}

func TestLedgerToolsAndDoneGate(t *testing.T) {
	s, idx, _ := planSession(t)
	id := string(firstNode(t, idx))

	f := callTool(t, s, "record_finding", map[string]any{"node_id": id, "severity": "blocker", "text": "double refund", "location": "a.go:1"})
	fid := f["record"].(map[string]any)["id"].(string)
	d := callTool(t, s, "record_decision", map[string]any{"question": "resume model?", "affects": []string{id}})
	did := d["record"].(map[string]any)["id"].(string)

	res, err := s.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "update_node_status", Arguments: map[string]any{"node_id": id, "status": "done"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatalf("done must be refused with an open blocker and decision: %+v", res)
	}
	msg := ""
	for _, c := range res.Content {
		if tc, ok := c.(*sdkmcp.TextContent); ok {
			msg += tc.Text
		}
	}
	if !strings.Contains(msg, fid) || !strings.Contains(msg, did) {
		t.Fatalf("error should name the blocking records: %s", msg)
	}

	led := callTool(t, s, "get_ledger", map[string]any{"node_id": id})
	sum := led["summary"].(map[string]any)
	if len(sum["open_findings"].([]any)) != 1 || len(sum["open_decisions"].([]any)) != 1 {
		t.Fatalf("%v", sum)
	}

	callTool(t, s, "resolve_finding", map[string]any{"finding_id": fid, "status": "resolved", "by": "dev"})
	callTool(t, s, "answer_decision", map[string]any{"decision_id": did, "answer": "resume protocol", "by": "owner"})
	led = callTool(t, s, "get_ledger", map[string]any{"node_id": id})
	sum = led["summary"].(map[string]any)
	if len(sum["open_findings"].([]any)) != 0 || len(sum["open_decisions"].([]any)) != 0 {
		t.Fatalf("%v", sum)
	}
}

func TestRunVerifyRecordsLedger(t *testing.T) {
	s, idx, _ := planSession(t)
	id := firstNode(t, idx)
	v := []string{"true"}
	if err := idx.Update(id, core.UpdateInput{Verify: &v}); err != nil {
		t.Fatal(err)
	}
	callTool(t, s, "run_verify", map[string]any{"node_id": string(id)})
	led := callTool(t, s, "get_ledger", map[string]any{"node_id": string(id)})
	sum := led["summary"].(map[string]any)
	if sum["verify_state"] != "pass" || len(sum["latest_verify"].([]any)) != 1 {
		t.Fatalf("%v", sum)
	}
}

func TestRecordToolsRejectBadInput(t *testing.T) {
	s, idx, _ := planSession(t)
	id := string(firstNode(t, idx))
	for name, args := range map[string]map[string]any{
		"record_finding":     {"node_id": id, "severity": "huge", "text": "x"},
		"record_review":      {"node_id": id, "verdict": "approve"},
		"resolve_finding":    {"finding_id": "nope", "status": "resolved"},
		"record_change_note": {"paths": []string{"go.mod"}, "reason": "r", "serves": []string{}},
	} {
		res, err := s.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%s should fail", name)
		}
	}
}

func TestGetNodeRoundAndTextSyncOverMCP(t *testing.T) {
	s, idx, _ := planSession(t)
	id := string(firstNode(t, idx))
	callTool(t, s, "record_finding", map[string]any{"node_id": id, "severity": "blocker", "text": "contract says enqueue", "text_sync": true})
	round := callTool(t, s, "get_node_round", map[string]any{"node_id": id})
	led := round["ledger"].(map[string]any)
	if len(led["open_findings"].([]any)) != 1 || len(led["text_stale"].([]any)) != 1 {
		t.Fatalf("%v", led)
	}
	if len(round["done_blockers"].([]any)) == 0 || round["brief"] == "" {
		t.Fatalf("%v", round)
	}
}
