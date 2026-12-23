package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/KoJaco/ambit/internal/core"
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

func TestPatchingADoneNodeIsNotGated(t *testing.T) {
	idx, _ := newModel(t)
	doJSON(t, idx, http.MethodPost, "/nodes", map[string]any{"id": "svc", "name": "Svc", "type": "service", "verify": []string{"true"}})
	if c := doJSON(t, idx, http.MethodPatch, "/nodes/svc", map[string]any{"status": "done", "override": "legacy"}).Code; c != http.StatusOK {
		t.Fatal(c)
	}
	// The UI sends status on every save. A node that is already done must stay editable.
	if c := doJSON(t, idx, http.MethodPatch, "/nodes/svc", map[string]any{"status": "done", "name": "Renamed"}).Code; c != http.StatusOK {
		t.Fatalf("saving a done node: %d", c)
	}
}

func TestLedgerPostRefusesForgeableAndDanglingRecords(t *testing.T) {
	idx, _ := newModel(t)
	doJSON(t, idx, http.MethodPost, "/nodes", map[string]any{"id": "svc", "name": "Svc", "type": "service"})
	for name, body := range map[string]map[string]any{
		"verify_run":     {"node_id": "svc", "command": "true", "result": "passed"},
		"finding_status": {"ref": "nope", "status": "resolved"},
		"finding":        {"node_id": "../x", "severity": "minor", "text": "x"},
	} {
		if c := doJSON(t, idx, http.MethodPost, "/ledger/"+name, body).Code; c != http.StatusBadRequest {
			t.Errorf("%s: %d", name, c)
		}
	}
	if c := doJSON(t, idx, http.MethodGet, "/ledger?node=..%2fx", nil).Code; c != http.StatusBadRequest {
		t.Fatalf("traversal: %d", c)
	}
}

func TestFindingsReportsTheDoneGatesRealAnswer(t *testing.T) {
	idx, _ := newModel(t)
	doJSON(t, idx, http.MethodPost, "/nodes", map[string]any{"id": "svc", "name": "Svc", "type": "service", "review": "required", "status": "needs_review"})
	m := decodeMap(t, getJSON(t, idx, "/findings"))
	b := m["done_blockers"].(map[string]any)
	if len(b["svc"].([]any)) == 0 {
		t.Fatalf("a review-required node without an approve review is blocked: %v", m)
	}
	doJSON(t, idx, http.MethodPost, "/ledger/review", map[string]any{"node_id": "svc", "verdict": "approve", "by": "ui"})
	m = decodeMap(t, getJSON(t, idx, "/findings"))
	if _, blocked := m["done_blockers"].(map[string]any)["svc"]; blocked {
		t.Fatalf("approved node should pass: %v", m)
	}
}

func TestReadinessEndpoint(t *testing.T) {
	idx, _ := newModel(t)
	if c := doJSON(t, idx, http.MethodPost, "/nodes", map[string]any{"id": "svc", "name": "Svc", "type": "service", "verify": []string{"true"}}).Code; c != http.StatusCreated {
		t.Fatal(c)
	}
	m := decodeMap(t, getJSON(t, idx, "/nodes/svc/readiness"))
	lines, _ := m["lines"].([]any)
	if len(lines) == 0 || m["unmet"] == nil || m["done_blockers"] == nil || m["may_set"] == nil {
		t.Fatalf("%v", m)
	}
	for _, k := range []string{"pass", "verdict", "state"} {
		if _, ok := m[k]; ok {
			t.Fatalf("readiness has no overall verdict, found %q", k)
		}
	}
	for _, base := range []string{"--output=x", "nope-not-a-ref"} {
		if code := doJSON(t, idx, http.MethodGet, "/nodes/svc/readiness?base="+base, nil).Code; code != http.StatusBadRequest {
			t.Fatalf("a bad base is the caller's mistake, got %d for %q", code, base)
		}
	}
	if code := doJSON(t, idx, http.MethodGet, "/nodes/ghost/readiness", nil).Code; code != http.StatusNotFound {
		t.Fatalf("unknown node: %d", code)
	}
}

func TestGetInboxFiltersByAssignee(t *testing.T) {
	idx, _ := newModel(t)
	doJSON(t, idx, http.MethodPost, "/nodes", map[string]any{"id": "svc", "name": "Svc", "type": "service"})
	doJSON(t, idx, http.MethodPost, "/ledger/finding", map[string]any{"node_id": "svc", "severity": "major", "text": "x"})
	m := decodeMap(t, getJSON(t, idx, "/inbox"))
	rows := m["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["kind"] != "finding" || rows[0].(map[string]any)["node_name"] != "Svc" {
		t.Fatalf("%v", m)
	}
	if n := len(decodeMap(t, getJSON(t, idx, "/inbox?assignee=agent"))["rows"].([]any)); n != 0 {
		t.Fatalf("%d", n)
	}
	if n := len(decodeMap(t, getJSON(t, idx, "/inbox?node=nope"))["rows"].([]any)); n != 0 {
		t.Fatalf("%d", n)
	}
	if rec := do(t, Handler(idx), http.MethodGet, "/inbox?assignee=robot"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad assignee: %d", rec.Code)
	}
}

func TestPostReportAndPromoteOverHTTP(t *testing.T) {
	idx, _ := newModel(t)
	if _, err := idx.Create(core.CreateInput{ID: "svc", Name: "Svc", Type: "service", NodeExtras: core.NodeExtras{Deliverables: []string{"docs/spike.md"}}}); err != nil {
		t.Fatal(err)
	}
	rec := doJSON(t, idx, http.MethodPost, "/ledger/report", map[string]any{"node_id": "svc", "title": "Spike", "text": "# body"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	id := decodeMap(t, rec.Body.String())["id"].(string)
	if rec := doJSON(t, idx, http.MethodPost, "/ledger/promote", map[string]any{"record_id": id, "path": "README.md"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a path outside the deliverables is refused: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, idx, http.MethodPost, "/ledger/promote", map[string]any{"record_id": id, "path": "docs/spike.md"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	pr := decodeMap(t, rec.Body.String())
	if pr["kind"] != "promotion" || pr["actor"] != "human" || pr["ref"] != id {
		t.Fatalf("%v", pr)
	}
	// Observations still cannot be posted over HTTP.
	if rec := doJSON(t, idx, http.MethodPost, "/ledger/observation", map[string]any{"node_id": "svc", "source": "scope", "state": "pass", "commit": "x"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("observation post: %d", rec.Code)
	}
}
