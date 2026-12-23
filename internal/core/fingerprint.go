package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// AmbitVersion is recorded in every environment fingerprint. The binary sets it at start.
var AmbitVersion = "dev"

const toolVersionTimeout = 5 * time.Second

var toolVersions sync.Map // resolved path -> first line of `--version`

// environmentFingerprint describes the machine a verify run happens on: OS, architecture, the
// ambit version, the version line of each tool the node requires ("missing" when absent) and
// which required environment variable NAMES are set. It also returns why the node cannot run
// here ("" when everything it requires is present).
func environmentFingerprint(ctx context.Context, dir string, req *Requires) (Fingerprint, string) {
	fp := Fingerprint{OS: runtime.GOOS, Arch: runtime.GOARCH, AmbitVersion: AmbitVersion}
	if req == nil {
		return fp, ""
	}
	var lacking []string
	if len(req.Tools) > 0 {
		fp.Tools = map[string]string{}
	}
	for _, t := range req.Tools {
		if !binaryAvailable(dir, t) {
			fp.Tools[t] = "missing"
			lacking = append(lacking, fmt.Sprintf("required tool %q not found", t))
			continue
		}
		fp.Tools[t] = toolVersion(ctx, dir, t)
	}
	if len(req.Env) > 0 {
		fp.Env = map[string]bool{}
	}
	for _, e := range req.Env {
		_, ok := os.LookupEnv(e)
		fp.Env[e] = ok
		if !ok {
			lacking = append(lacking, fmt.Sprintf("required environment variable %s is not set", e))
		}
	}
	return fp, strings.Join(lacking, "; ")
}

// toolVersion returns the first line of `tool --version`, cached per resolved path for the
// life of the process. A tool that does not answer gets "unknown".
func toolVersion(ctx context.Context, dir, tool string) string {
	path, err := exec.LookPath(tool)
	if err != nil {
		path = tool
	}
	if v, ok := toolVersions.Load(path); ok {
		return v.(string)
	}
	cctx, cancel := context.WithTimeout(ctx, toolVersionTimeout)
	defer cancel()
	arg := "--version"
	if tool == "go" {
		arg = "version" // go has no --version flag
	}
	cmd := exec.CommandContext(cctx, path, arg)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if err != nil || line == "" || len(line) > 200 {
		// Only a real answer is cached: a timeout or a tool without a version flag is not.
		return "unknown"
	}
	toolVersions.Store(path, line)
	return line
}
