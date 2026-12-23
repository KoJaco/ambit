package core

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestRequiresValidationAndRoundTrip(t *testing.T) {
	idx, dir := planRepo(t)
	for _, bad := range []Requires{
		{Tools: []string{"go test"}},
		{Env: []string{"DATABASE_URL=postgres://secret"}},
		{Env: []string{"1BAD"}},
		{Tools: []string{"-rf"}},
	} {
		bad := bad
		if _, err := idx.Create(CreateInput{ID: "x", Name: "X", Type: "service", NodeExtras: NodeExtras{Requires: &bad}}); !errors.Is(err, ErrBadNodeMeta) {
			t.Fatalf("%+v should be rejected: %v", bad, err)
		}
	}
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", NodeExtras: NodeExtras{Requires: &Requires{Tools: []string{"goose", "go", "go", " "}, Env: []string{"DATABASE_URL"}}}})
	idx = reopen(t, dir)
	n, _ := idx.Node("svc")
	if n.Requires == nil || strings.Join(n.Requires.Tools, ",") != "go,goose" || strings.Join(n.Requires.Env, ",") != "DATABASE_URL" {
		t.Fatalf("round trip: %+v", n.Requires)
	}
	// An update replaces it; an empty requires clears it.
	if err := idx.Update("svc", UpdateInput{NodeExtrasPatch: NodeExtrasPatch{Requires: &Requires{}}}); err != nil {
		t.Fatal(err)
	}
	n, _ = idx.Node("svc")
	if n.Requires != nil {
		t.Fatalf("cleared: %+v", n.Requires)
	}
}

func TestVerifyIsNotRunnableWhenRequiresAreMissingAndRecordsFingerprint(t *testing.T) {
	t.Setenv("AMBIT_TEST_NOT_SET", "")
	os.Unsetenv("AMBIT_TEST_NOT_SET")
	t.Setenv("AMBIT_TEST_SET", "secret-value")
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Verify: []string{"true"},
		NodeExtras: NodeExtras{Requires: &Requires{Tools: []string{"definitely-not-installed-xyz", "sh"}, Env: []string{"AMBIT_TEST_NOT_SET", "AMBIT_TEST_SET"}}}})
	rep, err := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != CheckFail || rep.NotRunnable != 1 || rep.Results[0].Status != VerifyNotRunnable {
		t.Fatalf("a missing requirement is not_runnable, and the command is not started: %+v", rep)
	}
	reason := rep.Results[0].Reason
	if !strings.Contains(reason, "definitely-not-installed-xyz") || !strings.Contains(reason, "AMBIT_TEST_NOT_SET") {
		t.Fatalf("reason names what is missing: %q", reason)
	}
	fp := rep.Fingerprint
	if fp == nil || fp.OS == "" || fp.Arch == "" || fp.Tools["definitely-not-installed-xyz"] != "missing" || fp.Env["AMBIT_TEST_NOT_SET"] || !fp.Env["AMBIT_TEST_SET"] {
		t.Fatalf("fingerprint: %+v", fp)
	}
	recs, err := idx.RecordVerifyRun(rep, "t")
	if err != nil || recs[0].State != ObsNotRunnable || recs[0].Fingerprint == nil {
		t.Fatalf("%+v %v", recs, err)
	}
	if b, _ := os.ReadFile(idx.ledgerDir() + "/svc/" + recs[0].ID + ".json"); strings.Contains(string(b), "secret-value") {
		t.Fatalf("values are never recorded:\n%s", b)
	}
}

func TestRequiredEnvReachesTheCommand(t *testing.T) {
	t.Setenv("AMBIT_TEST_REQ", "visible")
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Verify: []string{"test \"$(env | grep -c ^AMBIT_TEST_REQ=visible)\" = 1"},
		NodeExtras: NodeExtras{Requires: &Requires{Tools: []string{"env", "grep", "test"}, Env: []string{"AMBIT_TEST_REQ"}}}})
	rep, err := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if err != nil || rep.State != CheckPass {
		t.Fatalf("a required variable reaches the command: %+v %v", rep, err)
	}
}

func TestVerifyRequiresLint(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Verify: []string{"go test ./... && curl $API_URL"}})
	mustCreate(t, idx, CreateInput{ID: "ok", Name: "Ok", Type: "service", Verify: []string{"go test ./..."},
		NodeExtras: NodeExtras{Requires: &Requires{Tools: []string{"go"}}}})
	var found []LintFinding
	lintVerifyRequires(idx, LintSetting{}, func(f LintFinding) { found = append(found, f) })
	if len(found) != 1 || found[0].NodeID != "svc" || !strings.Contains(found[0].Message, "go, curl") && !strings.Contains(found[0].Message, "curl, go") || !strings.Contains(found[0].Message, "API_URL") {
		t.Fatalf("%+v", found)
	}
}
