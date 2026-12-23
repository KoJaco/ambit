package mcp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KoJaco/ambit/internal/core"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// scopedFixture is a git repo with nodes "a" (docs deliverable) and "b", and a session
// confined to a (or not scoped when node is "").
func scopedFixture(t *testing.T, node, role string) (*sdkmcp.ClientSession, *core.Index, string) {
	t.Helper()
	idx, dir := openFixture(t)
	gitInit(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", "base")
	for _, in := range []core.CreateInput{
		{ID: "a", Name: "A", Type: "service", NodeExtras: core.NodeExtras{Deliverables: []string{"docs/a.md"}}},
		{ID: "b", Name: "B", Type: "service"},
	} {
		if _, err := idx.Create(in); err != nil {
			t.Fatal(err)
		}
	}
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "ambit", Version: "v1"}, nil)
	registerTools(srv, &toolEnv{idx: idx, dir: dir, role: role, node: node, actor: "agent-a"})
	t1, t2 := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, t1, nil); err != nil {
		t.Fatal(err)
	}
	session, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "v1"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session, idx, dir
}

func toolFails(t *testing.T, s *sdkmcp.ClientSession, name string, args map[string]any, want string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: args})
	msg := ""
	if err != nil {
		msg = err.Error()
	} else if res.IsError {
		for _, c := range res.Content {
			if tc, ok := c.(*sdkmcp.TextContent); ok {
				msg += tc.Text
			}
		}
	} else {
		t.Fatalf("%s %v should have been refused", name, args)
	}
	if !strings.Contains(msg, want) {
		t.Fatalf("%s: %q does not mention %q", name, msg, want)
	}
}

func TestScopedSessionRegistersOnlyReadsAndOwnRecordTools(t *testing.T) {
	s, _, _ := scopedFixture(t, "a", "")
	names := toolNames(t, s)
	for _, n := range []string{"get_context", "get_readiness", "get_ledger", "list_inbox", "get_build_order", "record_claim", "record_observation", "record_report", "record_finding", "resolve_finding", "record_change_note", "record_review", "record_decision", "run_verify", "update_node_status"} {
		if !names[n] {
			t.Errorf("scoped session lacks %s", n)
		}
	}
	for _, n := range []string{"seed_model", "create_node", "update_node", "rename_node", "delete_node", "set_relationship", "delete_relationship", "set_constraints", "set_part", "withdraw_proposal", "check_dependents", "accept_proposal", "promote_record", "answer_decision"} {
		if n == "answer_decision" {
			continue // the owner answers; present for readers' sake, guarded by the node check
		}
		if names[n] {
			t.Errorf("scoped session must not have %s", n)
		}
	}
	arch, _, _ := scopedFixture(t, "a", RoleArchitect)
	if toolNames(t, arch)["promote_record"] {
		t.Error("a scoped session never promotes, even with the architect role")
	}
}

func TestScopedSessionWritesOnlyAboutItsNode(t *testing.T) {
	s, idx, _ := scopedFixture(t, "a", "")
	other, err := idx.AppendLedger(core.LedgerRecord{Kind: core.LedgerFinding, NodeID: "b", Severity: core.SeverityMinor, Text: "b's"})
	if err != nil {
		t.Fatal(err)
	}
	const confined = "confined to node"
	toolFails(t, s, "record_finding", map[string]any{"node_id": "b", "severity": "minor", "text": "x"}, confined)
	toolFails(t, s, "record_claim", map[string]any{"node_id": "b", "text": "x"}, confined)
	toolFails(t, s, "record_report", map[string]any{"node_id": "b", "title": "t", "text": "x"}, confined)
	toolFails(t, s, "record_review", map[string]any{"node_id": "b", "verdict": "approve", "reviewer": "r"}, confined)
	toolFails(t, s, "record_observation", map[string]any{"node_id": "b", "source": "scope", "state": "pass", "commit": "HEAD"}, confined)
	toolFails(t, s, "record_change_note", map[string]any{"paths": []string{"go.mod"}, "reason": "r", "serves": []string{"b"}}, confined)
	toolFails(t, s, "record_decision", map[string]any{"question": "q?", "affects": []string{"a", "b"}}, confined)
	toolFails(t, s, "resolve_finding", map[string]any{"finding_id": other.ID, "status": "resolved"}, confined)
	toolFails(t, s, "update_node_status", map[string]any{"node_id": "b", "status": "in_progress"}, confined)
	toolFails(t, s, "run_verify", map[string]any{"node_id": "b"}, confined)
	toolFails(t, s, "update_node_status", map[string]any{"node_id": "a", "status": "done"}, "cannot mark its node done")

	// Without a node id the session's own node is used.
	out := callTool(t, s, "record_finding", map[string]any{"severity": "minor", "text": "mine"})
	rec := out["record"].(map[string]any)
	if rec["node_id"] != "a" || rec["actor"] != "agent-a" || rec["role"] != "implementer" {
		t.Fatalf("%v", rec)
	}
	callTool(t, s, "record_change_note", map[string]any{"paths": []string{"go.mod"}, "reason": "r"})
	callTool(t, s, "update_node_status", map[string]any{"node_id": "a", "status": "in_progress"})
}

func TestObservationOriginIsStampedByAmbitNotTheCaller(t *testing.T) {
	s, _, dir := scopedFixture(t, "", "")
	head := strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	toolFails(t, s, "record_observation", map[string]any{"node_id": "a", "source": "scope", "state": "pass"}, "commit")
	toolFails(t, s, "record_observation", map[string]any{"node_id": "a", "source": "edge", "state": "pass", "commit": head}, "written by ambit")
	toolFails(t, s, "record_observation", map[string]any{"node_id": "a", "source": "scope", "state": "pass", "command": "scope", "commit": head, "origin": "ambit"}, "origin")
	out := callTool(t, s, "record_observation", map[string]any{"node_id": "a", "source": "scope", "state": "pass", "command": "scope", "commit": head})
	rec := out["record"].(map[string]any)
	if rec["origin"] != "agent" || rec["kind"] != "observation" {
		t.Fatalf("origin must be agent whatever the caller sends: %v", rec)
	}
	claim := callTool(t, s, "record_claim", map[string]any{"node_id": "a", "text": "docs exist", "paths": []string{"docs/a.md"}})
	if claim["record"].(map[string]any)["kind"] != "claim" {
		t.Fatalf("%v", claim)
	}
}

func TestReportAndPromoteOverMCP(t *testing.T) {
	scoped, _, dir := scopedFixture(t, "a", "")
	rep := callTool(t, scoped, "record_report", map[string]any{"title": "Spike", "text": "# Result\nit works"})
	id := rep["record"].(map[string]any)["id"].(string)

	idx, err := core.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "ambit", Version: "v1"}, nil)
	registerTools(srv, &toolEnv{idx: idx, dir: dir, role: RoleArchitect, actor: "architect"})
	t1, t2 := sdkmcp.NewInMemoryTransports()
	if _, err := srv.Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	arch, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "v1"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer arch.Close()
	toolFails(t, arch, "promote_record", map[string]any{"record_id": id, "path": "docs/elsewhere.md"}, "not one of node a's deliverables")
	out := callTool(t, arch, "promote_record", map[string]any{"record_id": id, "path": "docs/a.md"})
	pr := out["record"].(map[string]any)
	if pr["kind"] != "promotion" || pr["actor"] != "architect" || pr["ref"] != id {
		t.Fatalf("%v", pr)
	}
	got, err := os.ReadFile(filepath.Join(dir, "docs", "a.md"))
	if err != nil || string(got) != "# Result\nit works\n" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestRunWithRefusesAnUnknownNode(t *testing.T) {
	_, dir := openFixture(t)
	if err := RunWith(context.Background(), dir, Options{Node: "ghost"}); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("an unknown node must stop the server: %v", err)
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

func TestChangeRequestsOverMCP(t *testing.T) {
	scoped, _, dir := scopedFixture(t, "a", "")
	toolFails(t, scoped, "file_change_request", map[string]any{"from_node": "b", "to_node": "a", "text": "x"}, "confined to node")
	toolFails(t, scoped, "file_change_request", map[string]any{"to_node": "a", "text": "x"}, "two different")
	out := callTool(t, scoped, "file_change_request", map[string]any{"to_node": "b", "text": "export Sign", "blocks_source": true})
	rec := out["record"].(map[string]any)
	id := rec["id"].(string)
	if rec["from"] != "a" || rec["to"] != "b" || rec["actor"] != "agent-a" {
		t.Fatalf("%v", rec)
	}
	// The filer cannot accept or finish its own request.
	toolFails(t, scoped, "resolve_change_request", map[string]any{"request_id": id, "status": "accepted"}, "architect")
	toolFails(t, scoped, "resolve_change_request", map[string]any{"request_id": id, "status": "done"}, "only the node asked")

	idx, err := core.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(node, role string) *sdkmcp.ClientSession {
		srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "ambit", Version: "v1"}, nil)
		registerTools(srv, &toolEnv{idx: idx, dir: dir, role: role, node: node})
		t1, t2 := sdkmcp.NewInMemoryTransports()
		if _, err := srv.Connect(context.Background(), t1, nil); err != nil {
			t.Fatal(err)
		}
		s, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "v1"}, nil).Connect(context.Background(), t2, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	arch := mk("", RoleArchitect)
	toolFails(t, arch, "resolve_change_request", map[string]any{"request_id": id, "status": "declined"}, "reason")
	callTool(t, arch, "resolve_change_request", map[string]any{"request_id": id, "status": "accepted"})
	callTool(t, mk("b", ""), "resolve_change_request", map[string]any{"request_id": id, "status": "done"})
	toolFails(t, arch, "resolve_change_request", map[string]any{"request_id": id, "status": "declined", "reason": "late"}, "already done")
}

func TestConfirmContractIsScoped(t *testing.T) {
	s, _, dir := scopedFixture(t, "a", "")
	head := strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	toolFails(t, s, "confirm_contract", map[string]any{"node_id": "b", "commit": head}, "confined to node")
	out := callTool(t, s, "confirm_contract", map[string]any{"commit": head})
	rec := out["record"].(map[string]any)
	if rec["kind"] != "contract_confirm" || rec["node_id"] != "a" || rec["artifact"] == "" {
		t.Fatalf("%v", rec)
	}
}
