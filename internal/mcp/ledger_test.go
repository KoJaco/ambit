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

func TestAgentHandoffRequiresANoteAndIsReported(t *testing.T) {
	s, idx, _ := planSession(t)
	node := firstNode(t, idx)
	f, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: node, Severity: core.SeverityBlocker, Text: "double refund"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFindingStatus, Ref: f.ID, Status: core.FindingOpen, Assignee: core.AssigneeAgent, By: "ui"}); err != nil {
		t.Fatal(err)
	}

	// Still open, marked, and said so in the brief.
	open, _, err := idx.OpenLedgerItems()
	if err != nil || len(open) != 1 || open[0].Assignee != core.AssigneeAgent {
		t.Fatalf("%v %+v", err, open)
	}
	brief, err := idx.Brief(node)
	if err != nil || !strings.Contains(brief, "ASSIGNED TO YOU") {
		t.Fatalf("%v %s", err, brief)
	}

	res, err := s.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "resolve_finding", Arguments: map[string]any{"finding_id": f.ID, "status": "resolved"}})
	if err != nil || !res.IsError {
		t.Fatalf("resolving an assigned finding without a note must fail: %v %+v", err, res)
	}
	callTool(t, s, "resolve_finding", map[string]any{"finding_id": f.ID, "status": "resolved", "reason": "made refunds idempotent", "by": "dev"})

	closed, err := idx.AgentClosedFindings()
	if err != nil || len(closed) != 1 || closed[0].Finding.ID != f.ID || closed[0].Closing.Reason != "made refunds idempotent" {
		t.Fatalf("%v %+v", err, closed)
	}
}

func TestTakenBackFindingIsNotReportedAsAgentClosed(t *testing.T) {
	_, idx, _ := planSession(t)
	node := firstNode(t, idx)
	f, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: node, Severity: core.SeverityMinor, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []core.LedgerRecord{
		{Status: core.FindingOpen, Assignee: core.AssigneeAgent},
		{Status: core.FindingOpen},
		{Status: core.FindingResolved},
	} {
		r.Kind, r.Ref = core.LedgerFindingStatus, f.ID
		if _, err := idx.AppendLedger(r); err != nil {
			t.Fatal(err)
		}
	}
	if closed, err := idx.AgentClosedFindings(); err != nil || len(closed) != 0 {
		t.Fatalf("%v %+v", err, closed)
	}
	bad := core.LedgerRecord{Kind: core.LedgerFindingStatus, Ref: f.ID, Status: core.FindingOpen, Assignee: "bob"}
	if _, err := idx.AppendLedger(bad); err == nil {
		t.Fatal("an unknown assignee must be rejected")
	}
}

func TestNeedsOwnerLeavesTheAgentListAndStillBlocksDone(t *testing.T) {
	s, idx, _ := planSession(t)
	node := firstNode(t, idx)
	f, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: node, Severity: core.SeverityBlocker, Text: "which provider?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFindingStatus, Ref: f.ID, Status: core.FindingOpen, Assignee: core.AssigneeAgent, By: "ui"}); err != nil {
		t.Fatal(err)
	}
	res, err := s.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "resolve_finding", Arguments: map[string]any{"finding_id": f.ID, "status": "needs_owner"}})
	if err != nil || !res.IsError {
		t.Fatalf("needs_owner without a reason must fail: %v %+v", err, res)
	}
	callTool(t, s, "resolve_finding", map[string]any{"finding_id": f.ID, "status": "needs_owner", "reason": "a product call, not mine"})

	open, _, err := idx.OpenLedgerItems()
	if err != nil || len(open) != 1 || open[0].Assignee != "" || open[0].Current != core.FindingNeedsOwner {
		t.Fatalf("still unresolved, off the agent's list: %v %+v", err, open)
	}
	if closed, _ := idx.AgentClosedFindings(); len(closed) != 0 {
		t.Fatalf("needs_owner is not a close: %+v", closed)
	}
	sum, err := idx.LedgerSummaryFor(node)
	if err != nil || len(sum.OpenFindings) != 1 || sum.OpenFindings[0].Current != core.FindingNeedsOwner {
		t.Fatalf("%v %+v", err, sum.OpenFindings)
	}
	// A human can hand it back to the agent.
	if _, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFindingStatus, Ref: f.ID, Status: core.FindingOpen, Assignee: core.AssigneeAgent, By: "ui"}); err != nil {
		t.Fatal(err)
	}
	if open, _, _ := idx.OpenLedgerItems(); len(open) != 1 || open[0].Assignee != core.AssigneeAgent {
		t.Fatalf("%+v", open)
	}
}

func TestListInboxMatchesTheCoreList(t *testing.T) {
	s, idx, _ := planSession(t)
	node := firstNode(t, idx)
	f, _ := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: node, Severity: core.SeverityMajor, Text: "fix me"})
	idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: node, Severity: core.SeverityMinor, Text: "mine to keep"})
	idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFindingStatus, Ref: f.ID, Status: core.FindingOpen, Assignee: core.AssigneeAgent})
	out := callTool(t, s, "list_inbox", map[string]any{"assignee": "agent"})
	rows := out["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["key"] != f.ID || rows[0].(map[string]any)["assignee"] != "agent" {
		t.Fatalf("%v", out)
	}
	all := callTool(t, s, "list_inbox", map[string]any{})
	want, _ := idx.Inbox(core.InboxOptions{})
	if len(all["rows"].([]any)) != len(want) {
		t.Fatalf("%d vs %d", len(all["rows"].([]any)), len(want))
	}
}

func TestSessionRecordsCarryActorAndRole(t *testing.T) {
	_, idx, dir := planSession(t)
	node := firstNode(t, idx)
	for _, c := range []struct {
		role, actor, wantActor, wantRole string
	}{
		{"", "", "implementer", "implementer"},
		{RoleArchitect, "", "architect", "architect"},
		{RoleArchitect, "claude-opus", "claude-opus", "architect"},
	} {
		env := &toolEnv{idx: idx, dir: dir, role: c.role, actor: c.actor}
		_, out, err := env.handleRecordFinding(context.Background(), nil, recordFindingIn{NodeID: string(node), Severity: "minor", Text: "x", By: "free text"})
		if err != nil {
			t.Fatal(err)
		}
		r := out.Record
		if r.Actor != c.wantActor || r.Role != c.wantRole || r.By != "free text" {
			t.Fatalf("%+v want %s/%s", r, c.wantActor, c.wantRole)
		}
	}
}
