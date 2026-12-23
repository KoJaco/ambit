package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/KoJaco/ambit/internal/core"
)

// cmdAttribution prints which commits of a checkout belong to a node, found by the
// Ambit-Node trailer, with scope-only commits listed apart as unattributed.
func cmdAttribution(dir string, args []string, stdout, stderr io.Writer) int {
	var node, base, worktree string
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			fmt.Fprintln(stderr, "usage: ambit attribution --node id [--base ref] [--worktree path]")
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
			fmt.Fprintf(stderr, "ambit attribution: unknown flag %q\n", args[i])
			return 1
		}
		i++
	}
	if node == "" {
		fmt.Fprintln(stderr, "usage: ambit attribution --node id [--base ref] [--worktree path]")
		return 1
	}
	idx, err := core.Open(dir)
	if err != nil {
		fmt.Fprintf(stderr, "ambit attribution: %v\n", err)
		return 1
	}
	checkout, err := core.CheckoutDir(dir, worktree)
	if err != nil {
		fmt.Fprintf(stderr, "ambit attribution: %v\n", err)
		return 1
	}
	att, err := idx.NodeAttribution(checkout, core.NodeID(node), base)
	if err != nil {
		fmt.Fprintf(stderr, "ambit attribution: %v\n", err)
		return 1
	}
	out, _ := json.MarshalIndent(att, "", "  ")
	fmt.Fprintln(stdout, string(out))
	return 0
}
