package main

import (
	"fmt"
	"io"

	"github.com/KoJaco/ambit/internal/core"
)

const configUsage = "usage: ambit config drift-ignore add <glob>\n       ambit config shared-path add <glob>\n       ambit config done-policy architect on|off\n       ambit config lint <rule> off|advisory|enforced|reset\n"

// cmdConfig handles `ambit config drift-ignore add <glob>`, which adds a glob to the
// drift_ignore list in .arch/config.json.
func cmdConfig(dir string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 3 && args[0] == "done-policy" && args[1] == "architect" && (args[2] == "on" || args[2] == "off") {
		idx, err := core.Open(dir)
		if err != nil {
			fmt.Fprintf(stderr, "ambit config: %v\n", err)
			return 1
		}
		if err := idx.SetDonePolicy(core.DonePolicy{ArchitectMayMarkDone: args[2] == "on"}); err != nil {
			fmt.Fprintf(stderr, "ambit config: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "done_policy.architect_may_mark_done: %s\n", args[2])
		return 0
	}
	if len(args) == 3 && args[0] == "lint" {
		idx, err := core.Open(dir)
		if err != nil {
			fmt.Fprintf(stderr, "ambit config: %v\n", err)
			return 1
		}
		sev := args[2]
		if sev == "reset" {
			sev = ""
		}
		if err := idx.SetLintOverride(args[1], sev); err != nil {
			fmt.Fprintf(stderr, "ambit config: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "method_overrides.lint.%s: %s\n", args[1], args[2])
		return 0
	}
	if len(args) == 3 && args[0] == "shared-path" && args[1] == "add" {
		idx, err := core.Open(dir)
		if err != nil {
			fmt.Fprintf(stderr, "ambit config: %v\n", err)
			return 1
		}
		changed, err := idx.AddSharedPath(args[2])
		if err != nil {
			fmt.Fprintf(stderr, "ambit config: %v\n", err)
			return 1
		}
		if changed {
			fmt.Fprintf(stdout, "shared_paths: added %s\n", args[2])
		} else {
			fmt.Fprintf(stdout, "shared_paths: %s already present\n", args[2])
		}
		return 0
	}
	if len(args) != 3 || args[0] != "drift-ignore" || args[1] != "add" {
		fmt.Fprint(stderr, configUsage)
		return 1
	}
	idx, err := core.Open(dir)
	if err != nil {
		fmt.Fprintf(stderr, "ambit config: %v\n", err)
		return 1
	}
	changed, err := idx.AddDriftIgnore(args[2])
	if err != nil {
		fmt.Fprintf(stderr, "ambit config: %v\n", err)
		return 1
	}
	if changed {
		fmt.Fprintf(stdout, "drift_ignore: added %s\n", args[2])
	} else {
		fmt.Fprintf(stdout, "drift_ignore: %s already present\n", args[2])
	}
	return 0
}
