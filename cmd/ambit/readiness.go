package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/KoJaco/ambit/internal/core"
)

const readinessUsage = "usage: ambit readiness --node id [--base ref] [--worktree path] [--json]"

// cmdReadiness prints what the ledger says about a node: evidence lines with their commit,
// staleness and acknowledgements, and what is unmet. It runs nothing and records nothing.
func cmdReadiness(dir string, args []string, stdout, stderr io.Writer) int {
	var node, base, worktree string
	asJSON := false
	for i := 0; i < len(args); i++ {
		if args[i] == "--json" {
			asJSON = true
			continue
		}
		if i+1 >= len(args) {
			fmt.Fprintln(stderr, readinessUsage)
			return 1
		}
		switch args[i] {
		case "--node":
			node = args[i+1]
		case "--base":
			base = args[i+1]
		case "--worktree":
			worktree = args[i+1]
		default:
			fmt.Fprintf(stderr, "ambit readiness: unknown flag %q\n", args[i])
			return 1
		}
		i++
	}
	if node == "" {
		fmt.Fprintln(stderr, readinessUsage)
		return 1
	}
	idx, err := core.Open(dir)
	if err != nil {
		fmt.Fprintf(stderr, "ambit readiness: %v\n", err)
		return 1
	}
	rd, err := idx.Readiness(core.ReadinessOptions{Root: dir, FilesDir: worktree, NodeID: core.NodeID(node), Base: base})
	if err != nil {
		fmt.Fprintf(stderr, "ambit readiness: %v\n", err)
		return 1
	}
	if asJSON {
		out, _ := json.MarshalIndent(rd, "", "  ")
		fmt.Fprintln(stdout, string(out))
		return 0
	}
	fmt.Fprintf(stdout, "%s at %s\n", rd.NodeID, shortOrDash(rd.Head))
	for _, l := range rd.Lines {
		name := l.Kind
		if l.Name != "" {
			name += " " + l.Name
		}
		var notes []string
		if l.Commit != "" {
			notes = append(notes, "at "+shortOrDash(l.Commit))
		}
		switch {
		case l.Unbound:
			notes = append(notes, "unbound (no commit recorded)")
		case l.Staleness.Stale:
			notes = append(notes, "STALE: "+l.Staleness.Reason)
		case l.Staleness.Unknown:
			notes = append(notes, "age unknown: "+l.Staleness.Reason)
		}
		if l.Acknowledged != nil {
			if l.Staleness.Stale {
				notes = append(notes, "earlier acknowledgement, scope changed since: "+l.Acknowledged.Reason)
			} else {
				notes = append(notes, "acknowledged: "+l.Acknowledged.Reason)
			}
		}
		fmt.Fprintf(stdout, "  %-14s %-14s %s\n", name, l.State, strings.Join(notes, "; "))
	}
	if len(rd.Unmet) > 0 {
		fmt.Fprintln(stdout, "unmet:")
		for _, u := range rd.Unmet {
			fmt.Fprintf(stdout, "  - %s\n", u)
		}
	}
	for _, b := range rd.DoneBlockers {
		fmt.Fprintf(stdout, "done is blocked: %s\n", b)
	}
	for _, w := range rd.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", w)
	}
	fmt.Fprintf(stdout, "may set: %s\n", orNone(rd.MaySet.FinishStatus))
	return 0
}

func shortOrDash(sha string) string {
	if sha == "" {
		return "-"
	}
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func orNone(s string) string {
	if s == "" {
		return "nothing (report to the architect)"
	}
	return s
}
