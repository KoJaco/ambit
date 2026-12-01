package main

import (
	"fmt"
	"io"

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
	flags := map[string]string{}
	for i := 1; i < len(args); i++ {
		if len(args[i]) > 2 && args[i][:2] == "--" && i+1 < len(args) {
			flags[args[i][2:]] = args[i+1]
			i++
			continue
		}
		fmt.Fprint(stderr, ledgerUsage)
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
		rec := core.LedgerRecord{Kind: kind, NodeID: core.NodeID(flags["node"]), By: flags["by"], Commit: flags["commit"]}
		switch kind {
		case core.LedgerVerifyRun:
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
