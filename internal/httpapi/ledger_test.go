package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestLedgerHTTPAndDoneGate(t *testing.T) {
	idx, _ := newModel(t)
	post := func(path string, body map[string]any) int {
		return doJSON(t, idx, http.MethodPost, path, body).Code
	}
	patch := func(body map[string]any) int {
		return doJSON(t, idx, http.MethodPatch, "/nodes/svc", body).Code
	}
	if c := post("/nodes", map[string]any{"id": "svc", "name": "Svc", "type": "service"}); c != http.StatusCreated {
		t.Fatal(c)
	}
	if c := post("/ledger/finding", map[string]any{"node_id": "svc", "severity": "blocker", "text": "deadlock"}); c != http.StatusCreated {
		t.Fatal(c)
	}
	if c := post("/ledger/override", map[string]any{"node_id": "svc", "reason": "x", "by": "y"}); c != http.StatusBadRequest {
		t.Fatalf("override must not be postable: %d", c)
	}
	if c := post("/ledger/finding", map[string]any{"node_id": "svc", "severity": "nope", "text": "x"}); c != http.StatusBadRequest {
		t.Fatal(c)
	}
	m := decodeMap(t, getJSON(t, idx, "/findings"))
	if len(m["findings"].([]any)) != 1 {
		t.Fatalf("%v", m)
	}
	l := decodeMap(t, getJSON(t, idx, "/ledger?node=svc"))
	if len(l["records"].([]any)) != 1 || l["summary"] == nil {
		t.Fatalf("%v", l)
	}
	if c := patch(map[string]any{"status": "done"}); c != http.StatusConflict {
		t.Fatalf("done with an open blocker: %d", c)
	}
	if c := patch(map[string]any{"status": "needs_review"}); c != http.StatusOK {
		t.Fatalf("other statuses are not gated: %d", c)
	}
	if c := patch(map[string]any{"status": "done", "override": "hotfix"}); c != http.StatusOK {
		t.Fatalf("override: %d", c)
	}
	if body := getJSON(t, idx, "/ledger?node=svc"); !strings.Contains(strings.ReplaceAll(body, " ", ""), `"kind":"override"`) {
		t.Fatalf("override not recorded: %s", body)
	}
}
