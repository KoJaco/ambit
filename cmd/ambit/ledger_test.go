package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KoJaco/ambit/internal/core"
)

func TestLedgerPostAndListFromCI(t *testing.T) {
	dir := t.TempDir()
	if err := core.Init(dir); err != nil {
		t.Fatal(err)
	}
	idx, err := core.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Create(core.CreateInput{ID: "api", Name: "API", Type: "service"}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	code := cmdLedger(dir, []string{"post", "--kind", "verify_run", "--node", "api", "--command", "go test ./...", "--result", "passed", "--commit", "abc123", "--by", "ci"}, &out, &errb)
	if code != 0 {
		t.Fatalf("%d %s", code, errb.String())
	}
	id := strings.TrimSpace(out.String())
	if _, err := os.Stat(filepath.Join(dir, ".arch", "ledger", "api", id+".json")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := cmdLedger(dir, []string{"list", "--node", "api"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "verify_run") {
		t.Fatalf("%d %q %s", code, out.String(), errb.String())
	}
	errb.Reset()
	if code := cmdLedger(dir, []string{"post", "--kind", "verify_run", "--node", "api", "--command", "x", "--result", "great"}, &out, &errb); code == 0 {
		t.Fatal("bad result must fail")
	}
	if code := cmdLedger(dir, []string{"post", "--kind", "override", "--node", "api"}, &out, &errb); code == 0 {
		t.Fatal("override is not postable")
	}
}

func TestLedgerCLIStampsStrictFlagsAndRequiresCommit(t *testing.T) {
	dir := t.TempDir()
	if err := core.Init(dir); err != nil {
		t.Fatal(err)
	}
	idx, _ := core.Open(dir)
	if _, err := idx.Create(core.CreateInput{ID: "api", Name: "API", Type: "service"}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := cmdLedger(dir, []string{"post", "--kind", "verify_run", "--node", "api", "--command", "x", "--result", "passed"}, &out, &errb); code == 0 {
		t.Fatal("a verify_run without --commit must fail")
	}
	if code := cmdLedger(dir, []string{"post", "--kind", "verify_run", "--node", "api", "--command", "x", "--result", "passed", "--comit", "abc"}, &out, &errb); code == 0 || !strings.Contains(errb.String(), "unknown or incomplete flag") {
		t.Fatalf("typo'd flag: %d %s", code, errb.String())
	}
	if code := cmdLedger(dir, []string{"post", "--kind", "verify_run", "--node", "../x", "--command", "x", "--result", "passed", "--commit", "c"}, &out, &errb); code == 0 {
		t.Fatal("traversal")
	}
	out.Reset()
	if code := cmdLedger(dir, []string{"post", "--kind", "review", "--node", "api", "--verdict", "approve"}, &out, &errb); code != 0 {
		t.Fatalf("review: %s", errb.String())
	}
	recs, _ := idx.ReadLedger("api")
	if len(recs) != 1 || recs[0].By != "cli" {
		t.Fatalf("CLI records are stamped: %+v", recs)
	}
	if code := cmdLedger(dir, []string{"nope"}, &out, &errb); code == 0 {
		t.Fatal("unknown subcommand")
	}
}

func TestLedgerCLIPostsNewKinds(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	if err := core.Init(dir); err != nil {
		t.Fatal(err)
	}
	idx, _ := core.Open(dir)
	if _, err := idx.Create(core.CreateInput{ID: "api", Name: "API", Type: "service"}); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "model")
	head := strings.TrimSpace(git(t, dir, "rev-parse", "HEAD"))
	post := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := cmdLedger(dir, append([]string{"post"}, args...), &out, &errb)
		return code, strings.TrimSpace(out.String()), errb.String()
	}
	if code, _, _ := post("--kind", "observation", "--node", "api", "--source", "repo", "--state", "pass", "--command", "go test ./..."); code == 0 {
		t.Fatal("an observation must name its commit")
	}
	code, obsID, msg := post("--kind", "observation", "--node", "api", "--source", "repo", "--state", "pass", "--command", "go test ./...", "--commit", head, "--artifact", "ci-run-42", "--actor", "ci")
	if code != 0 {
		t.Fatalf("%s", msg)
	}
	if code, _, msg := post("--kind", "claim", "--node", "api", "--text", "handler exists", "--paths", "a.go,b.go"); code != 0 {
		t.Fatalf("%s", msg)
	}
	if code, _, msg := post("--kind", "merge", "--node", "api", "--commit", head, "--observation-ids", obsID, "--branch", "stage/x"); code != 0 {
		t.Fatalf("%s", msg)
	}
	// Without ids, repo_verify runs at the merge commit (here: nothing configured).
	code, mergeID, msg := post("--kind", "merge", "--node", "api", "--commit", head)
	if code != 0 {
		t.Fatalf("%s", msg)
	}
	recs, _ := core.Open(dir)
	all, _ := recs.ReadLedger("api")
	var merge *core.LedgerRecord
	for i := range all {
		if all[i].ID == mergeID {
			merge = &all[i]
		}
	}
	if merge == nil || len(merge.ObservationIDs) != 1 {
		t.Fatalf("merge links the repo observation it ran: %+v", merge)
	}
	if code, _, _ := post("--kind", "acknowledge", "--ref", obsID); code == 0 {
		t.Fatal("acknowledge needs a reason")
	}
	if code, _, msg := post("--kind", "acknowledge", "--ref", obsID, "--reason", "typo fix"); code != 0 {
		t.Fatalf("%s", msg)
	}
	var out, errb bytes.Buffer
	if code := cmdLedger(dir, []string{"observe", "--source", "deliverables", "--node", "api"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "not_configured") {
		t.Fatalf("%d %q %s", code, out.String(), errb.String())
	}
}

func TestReadinessCLIListsLinesAndUnmet(t *testing.T) {
	dir := t.TempDir()
	if err := core.Init(dir); err != nil {
		t.Fatal(err)
	}
	idx, err := core.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Create(core.CreateInput{ID: "api", Name: "API", Type: "service", Verify: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := cmdReadiness(dir, []string{"--node", "api"}, &out, &errb); code != 0 {
		t.Fatalf("%d %s", code, errb.String())
	}
	for _, want := range []string{"verify true", "missing", "unmet:", "may set:"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}
	out.Reset()
	if code := cmdReadiness(dir, []string{"--node", "api", "--json"}, &out, &errb); code != 0 || !strings.Contains(out.String(), `"lines"`) {
		t.Fatalf("json: %d %s", code, out.String())
	}
	if code := cmdReadiness(dir, []string{"--node", "ghost"}, &out, &errb); code == 0 {
		t.Fatal("unknown node must fail")
	}
	if code := cmdReadiness(dir, nil, &out, &errb); code == 0 {
		t.Fatal("usage")
	}
}
