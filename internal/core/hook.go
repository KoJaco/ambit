package core

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// hookScript runs `ambit check` from PATH, falling back to npx. It embeds no
// absolute path, so it survives upgrades and moves of the installing binary.
const hookScript = `#!/bin/sh
if command -v ambit >/dev/null 2>&1; then
  exec ambit check
else
  exec npx --yes @kojaco/ambit check
fi
`

// trailerHookScript stamps the Ambit commit trailers (see StampTrailers). It never fails a
// commit: without ambit or npx on the machine it does nothing.
const trailerHookScript = `#!/bin/sh
if command -v ambit >/dev/null 2>&1; then
  ambit trailer "$1" "$2" || true
elif command -v npx >/dev/null 2>&1; then
  npx --yes @kojaco/ambit trailer "$1" "$2" || true
fi
exit 0
`

// HookReport says what InstallHook did with each hook.
type HookReport struct {
	// Written are the hook files created now; Present are existing ones already identical to
	// what ambit installs; Refused are existing ones that differ and were left unchanged.
	Written, Present, Refused []string
}

// InstallHook writes the pre-commit hook (runs `ambit check`) and the prepare-commit-msg hook
// (adds the Ambit-Node commit trailer) via PATH or npx. A hook that already exists and differs
// is left unchanged and named in the error; an identical one counts as installed. The other
// hooks are still written either way. Hooks live in the repository's shared hooks directory
// (core.hooksPath is honoured), so every worktree of the repository gets them.
func InstallHook(dir string) error {
	_, err := InstallHooks(dir)
	return err
}

// InstallHooks is InstallHook with a report of what happened to each hook.
func InstallHooks(dir string) (HookReport, error) {
	var rep HookReport
	if dir == "" {
		dir = "."
	}
	hooks, err := gitPath(dir, "hooks")
	if err != nil {
		return rep, err
	}
	for _, h := range []struct{ name, script string }{{"pre-commit", hookScript}, {"prepare-commit-msg", trailerHookScript}} {
		path := filepath.Join(hooks, h.name)
		if existing, err := os.ReadFile(path); err == nil {
			if string(existing) == h.script {
				rep.Present = append(rep.Present, path)
			} else {
				rep.Refused = append(rep.Refused, path)
			}
			continue
		} else if !os.IsNotExist(err) {
			return rep, err
		}
		if err := os.MkdirAll(hooks, 0o755); err != nil {
			return rep, err
		}
		if err := os.WriteFile(path, []byte(h.script), 0o755); err != nil {
			return rep, err
		}
		rep.Written = append(rep.Written, path)
	}
	if len(rep.Refused) > 0 {
		return rep, fmt.Errorf("refused to overwrite %s (it differs from the hook ambit installs; add the command to it by hand)", strings.Join(rep.Refused, ", "))
	}
	return rep, nil
}

func gitPath(dir, name string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--git-path", name)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git rev-parse --git-path %s: %s", name, msg)
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return "", fmt.Errorf("git rev-parse --git-path %s: empty path", name)
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p, nil
}
