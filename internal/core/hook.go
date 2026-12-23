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

// InstallHook writes the pre-commit hook (runs `ambit check`) and the prepare-commit-msg hook
// (adds the Ambit-Node commit trailer) via PATH or npx. A hook that already exists is left
// unchanged; the others are still written, and the error names what was refused. Hooks live
// in the repository's shared hooks directory (core.hooksPath is honoured), so every worktree
// of the repository gets them.
func InstallHook(dir string) error {
	if dir == "" {
		dir = "."
	}
	hooks, err := gitPath(dir, "hooks")
	if err != nil {
		return err
	}
	var refused []string
	for _, h := range []struct{ name, script string }{{"pre-commit", hookScript}, {"prepare-commit-msg", trailerHookScript}} {
		path := filepath.Join(hooks, h.name)
		if _, err := os.Stat(path); err == nil {
			refused = append(refused, path)
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.MkdirAll(hooks, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(h.script), 0o755); err != nil {
			return err
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("refused to overwrite %s", strings.Join(refused, ", "))
	}
	return nil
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
