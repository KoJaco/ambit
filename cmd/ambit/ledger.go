package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/KoJaco/ambit/internal/core"
)

const ledgerUsage = `usage: ambit ledger post --kind verify_run --node ID --command CMD --result passed|failed|timeout|not_runnable [--commit SHA] [--by WHO]
       ambit ledger post --kind finding --node ID --severity blocker|major|minor --text TEXT [--location PATH:LINE] [--by WHO]
       ambit ledger post --kind review --node ID --verdict approve|changes|blocker --by WHO [--commit SHA]
       ambit ledger list [--node ID]
`

// cmdLedger appends evidence to the committed ledger (.arch/ledger/) from a script or CI job,
// or lists it. CI records a verify run with the command, the commit and the result; commit the
// new file (or let the job push it) so the evidence is shared. Evidence is stored, not judged.
func cmdLedger(dir string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, ledgerUsage)
		return 1
	}
	known := map[string]bool{"kind": true, "node": true, "command": true, "result": true, "commit": true, "by": true, "severity": true, "text": true, "location": true, "verdict": true}
	flags := map[string]string{}
	for i := 1; i < len(args); i++ {
		name := strings.TrimPrefix(args[i], "--")
		if strings.HasPrefix(args[i], "--") && known[name] && i+1 < len(args) {
			flags[name] = args[i+1]
			i++
			continue
		}
		fmt.Fprintf(stderr, "ambit ledger: unknown or incomplete flag %q (flags take a separate value, not --flag=value)\n%s", args[i], ledgerUsage)
		return 1
	}
	idx, err := core.Open(dir)
	if err != nil {
		fmt.Fprintf(stderr, "ambit ledger: %v\n", err)
		return 1
	}
	switch args[0] {
	case "list":
		recs, err := idx.ReadLedger(core.NodeID(flags["node"]))
		if err != nil {
			fmt.Fprintf(stderr, "ambit ledger: %v\n", err)
			return 1
		}
		for _, r := range recs {
			fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", r.ID, r.Kind, r.NodeID, firstNonEmpty(r.Result, r.Verdict, r.Severity, r.Status))
		}
		return 0
	case "post":
		kind := core.LedgerKind(flags["kind"])
		// Records posted from a shell are stamped "cli:" so a reader can tell them from evidence
		// ambit produced itself (run_verify). Verify runs must name the commit they are about.
		by := "cli:" + strings.TrimPrefix(flags["by"], "cli:")
		if flags["by"] == "" {
			by = "cli"
		}
		rec := core.LedgerRecord{Kind: kind, NodeID: core.NodeID(flags["node"]), By: by, Commit: flags["commit"]}
		switch kind {
		case core.LedgerVerifyRun:
			if flags["commit"] == "" {
				fmt.Fprintln(stderr, "ambit ledger: a verify_run must name the commit it ran against (--commit)")
				return 1
			}
			rec.Command, rec.Result = flags["command"], flags["result"]
		case core.LedgerFinding:
			rec.Severity, rec.Text, rec.Location = flags["severity"], flags["text"], flags["location"]
		case core.LedgerReview:
			rec.Verdict = flags["verdict"]
		default:
			fmt.Fprint(stderr, ledgerUsage)
			return 1
		}
		out, err := idx.AppendLedger(rec)
		if err != nil {
			fmt.Fprintf(stderr, "ambit ledger: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, out.ID)
		return 0
	}
	fmt.Fprint(stderr, ledgerUsage)
	return 1
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
