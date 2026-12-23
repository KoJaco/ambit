package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KoJaco/ambit/internal/core"
)

func TestHookInstallWritesThenRefuses(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	run(t, dir, binPath, "hook", "install")
	path := filepath.Join(dir, ".git", "hooks", "pre-commit")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(first)
	if !strings.HasPrefix(text, "#!/bin/sh\n") ||
		!strings.Contains(text, "command -v ambit") ||
		!strings.Contains(text, "exec ambit check") ||
		!strings.Contains(text, "exec npx --yes @kojaco/ambit check") ||
		strings.Contains(text, binPath) || strings.Contains(text, filepath.Dir(binPath)) {
		t.Fatalf("hook:\n%s", text)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("mode %v", info.Mode())
	}

	// Running it again is not a failure: the hooks are already what ambit installs.
	out := run(t, dir, binPath, "hook", "install")
	if !strings.Contains(out, "already installed") || strings.Contains(out, "refused") {
		t.Fatalf("output %q", out)
	}
	// A hook that differs is refused and left alone.
	if err := os.WriteFile(path, append(first, []byte("echo extra\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	edited, _ := os.ReadFile(path)
	if out := runFail(t, dir, binPath, "hook", "install"); !strings.Contains(out, "refused") {
		t.Fatalf("output %q", out)
	}
	first = edited
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("hook changed\n%s", second)
	}
}

func TestHookInstallLeavesExistingHook(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	path := filepath.Join(dir, ".git", "hooks", "pre-commit")
	original := []byte("#!/bin/sh\necho custom\n")
	if err := os.WriteFile(path, original, 0o755); err != nil {
		t.Fatal(err)
	}
	out := runFail(t, dir, binPath, "hook", "install")
	if !strings.Contains(out, "refused") {
		t.Fatalf("output %q", out)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, got) {
		t.Fatalf("hook changed\n%s", got)
	}
}

func runFail(t *testing.T, dir, bin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected failure, output:\n%s", out)
	}
	return string(out)
}

func TestHookInstallAlsoWritesTrailerHook(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	run(t, dir, binPath, "hook", "install")
	data, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", "prepare-commit-msg"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `ambit trailer "$1" "$2"`) || !strings.Contains(string(data), "exit 0") {
		t.Fatalf("prepare-commit-msg:\n%s", data)
	}
	// An existing pre-commit hook is refused, but the trailer hook is still written.
	dir2 := t.TempDir()
	gitInit(t, dir2)
	pre := filepath.Join(dir2, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(pre, []byte("#!/bin/sh\necho custom\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := runFail(t, dir2, binPath, "hook", "install")
	if !strings.Contains(out, "pre-commit") || !strings.Contains(out, "refused") {
		t.Fatalf("output %q", out)
	}
	if _, err := os.Stat(filepath.Join(dir2, ".git", "hooks", "prepare-commit-msg")); err != nil {
		t.Fatalf("the trailer hook is written even when pre-commit is refused: %v", err)
	}
}

func TestTrailerHookStampsTheCommit(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	run(t, dir, binPath, "init", dir)
	run(t, dir, binPath, "hook", "install")
	// The hook calls `ambit` from PATH.
	env := append(os.Environ(), "PATH="+filepath.Dir(binPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
	idx, err := core.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Create(core.CreateInput{ID: "svc", Name: "Svc", Type: "service"}); err != nil {
		t.Fatal(err)
	}
	node := "svc"
	commit := func(msg string, extra ...string) string {
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(msg), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "--no-verify", "-m", msg}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = append(env, extra...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		cmd := exec.Command("git", "log", "-1", "--format=%B")
		cmd.Dir = dir
		out, _ := cmd.Output()
		return string(out)
	}
	if got := commit("no node", "AMBIT_NODE="); strings.Contains(got, "Ambit-Node") {
		t.Fatalf("no node resolved: nothing stamped, commit not blocked:\n%s", got)
	}
	got := commit("with node", "AMBIT_NODE="+node, "AMBIT_ACTOR=architect", "AMBIT_MILESTONE=ui")
	for _, want := range []string{"Ambit-Node: " + node, "Ambit-Actor: architect", "Ambit-Milestone: ui"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	got = commit("keeps\n\nAmbit-Node: other-node", "AMBIT_NODE="+node)
	if strings.Contains(got, "Ambit-Node: "+node) || !strings.Contains(got, "Ambit-Node: other-node") {
		t.Fatalf("an existing trailer is never replaced:\n%s", got)
	}
	if got := commit("typo", "AMBIT_NODE=ghost"); strings.Contains(got, "Ambit-Node") {
		t.Fatalf("an unknown node is not stamped:\n%s", got)
	}
}
