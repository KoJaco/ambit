package core

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// StampTrailers adds the Ambit commit trailers to the commit message in msgFile (the file git
// passes to prepare-commit-msg). The node comes from AMBIT_NODE, else the checkout's assignment;
// the actor from AMBIT_ACTOR and the milestone from AMBIT_MILESTONE. A trailer already in the
// message is never replaced, merge and squash messages are left alone, and when no node can be
// resolved nothing is written: a hook must never block a commit. Problems go to warn.
func StampTrailers(dir, msgFile, source string, warn io.Writer) error {
	switch source {
	case "merge", "squash":
		return nil
	}
	node := strings.TrimSpace(os.Getenv("AMBIT_NODE"))
	var idx *Index
	if i, err := Open(dir); err == nil {
		idx = i
	}
	if node == "" && idx != nil && idx.Assignment != nil {
		node = string(idx.Assignment.NodeID)
	}
	if node == "" {
		return nil
	}
	if idx != nil && !idx.HasNode(NodeID(node)) {
		if warn != nil {
			fmt.Fprintf(warn, "ambit: no node %q in the model; commit left without an %s trailer\n", node, TrailerNode)
		}
		return nil
	}
	args := []string{"interpret-trailers", "--in-place", "--if-exists", "doNothing", "--trailer", TrailerNode + ": " + node}
	if actor := trailerValue(os.Getenv("AMBIT_ACTOR")); actor != "" {
		args = append(args, "--trailer", TrailerActor+": "+actor)
	}
	if ms := trailerValue(os.Getenv("AMBIT_MILESTONE")); ms != "" {
		args = append(args, "--trailer", TrailerMilestone+": "+ms)
	}
	args = append(args, msgFile)
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		if warn != nil {
			fmt.Fprintf(warn, "ambit: could not add trailers: %v: %s\n", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// trailerValue keeps a trailer value to one short line.
func trailerValue(v string) string {
	v = strings.TrimSpace(strings.SplitN(v, "\n", 2)[0])
	if len(v) > 100 {
		v = v[:100]
	}
	return v
}
