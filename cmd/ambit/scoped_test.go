package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestParseMCPArgsNodeAndActor(t *testing.T) {
	_, opts, err := parseMCPArgs([]string{"--node", "api", "--actor=agent-1", "proj"})
	if err != nil || opts.Node != "api" || opts.Actor != "agent-1" {
		t.Fatalf("%+v %v", opts, err)
	}
	for _, bad := range [][]string{{"--node"}, {"--actor", " "}, {"--node="}} {
		if _, _, err := parseMCPArgs(bad); err == nil {
			t.Fatalf("%v should be refused", bad)
		}
	}
}

func TestMCPConfigPrintsAScopedEntry(t *testing.T) {
	var out, errw bytes.Buffer
	if code := cmdMCPConfig([]string{"--node", "api", "--actor", "agent-api"}, &out, &errw); code != 0 {
		t.Fatal(errw.String())
	}
	var doc struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	e := doc.Servers["ambit-api"]
	if e.Command != "ambit" || len(e.Args) != 5 || e.Args[0] != "mcp" || e.Args[1] != "--node" || e.Args[2] != "api" || e.Args[4] != "agent-api" {
		t.Fatalf("%+v", e)
	}
	out.Reset()
	if code := cmdMCPConfig([]string{"--node", "api", "--npx"}, &out, &errw); code != 0 || !bytes.Contains(out.Bytes(), []byte("@kojaco/ambit")) {
		t.Fatalf("npx: %s", out.String())
	}
	if code := cmdMCPConfig(nil, &out, &errw); code == 0 {
		t.Fatal("a node is required")
	}
}

func TestConfigSharedPathAdd(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	run(t, dir, binPath, "init", dir)
	var out, errw bytes.Buffer
	if code := cmdConfig(dir, []string{"shared-path", "add", "go.mod"}, &out, &errw); code != 0 || !bytes.Contains(out.Bytes(), []byte("added go.mod")) {
		t.Fatalf("%d %s %s", code, out.String(), errw.String())
	}
	out.Reset()
	if code := cmdConfig(dir, []string{"shared-path", "add", "go.mod"}, &out, &errw); code != 0 || !bytes.Contains(out.Bytes(), []byte("already present")) {
		t.Fatalf("%d %s", code, out.String())
	}
	if code := cmdConfig(dir, []string{"shared-path", "add", "[bad"}, &out, &errw); code == 0 {
		t.Fatal("an invalid glob is refused")
	}
}
