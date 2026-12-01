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
