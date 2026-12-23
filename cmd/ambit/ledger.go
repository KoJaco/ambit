package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/KoJaco/ambit/internal/core"
)

const ledgerUsage = `usage: ambit ledger post --kind verify_run --node ID --command CMD --result passed|failed|timeout|not_runnable [--commit SHA] [--by WHO]
       ambit ledger post --kind observation --node ID --source verify|scope|deliverables|drift|edge|repo --state pass|fail|not_configured|not_runnable [--command CMD] [--reason TEXT] [--commit SHA] [--range BASE..HEAD] [--artifact REF]
       ambit ledger post --kind finding --node ID --severity blocker|major|minor --text TEXT [--location PATH:LINE] [--by WHO]
       ambit ledger post --kind review --node ID --verdict approve|changes|blocker --by WHO [--commit SHA]
       ambit ledger post --kind claim --node ID --text TEXT [--paths a,b] [--commit SHA]
       ambit ledger post --kind merge --node ID --commit SHA [--branch NAME] [--observation-ids a,b]   (runs repo_verify from config at the commit when no ids are given)
       ambit ledger post --kind amendment --node ID --ref RECORD_ID --text TEXT
       ambit ledger post --kind contract_confirm --node ID --commit SHA
       ambit ledger post --kind change_request --from ID --to ID --text TEXT [--paths a,b]
       ambit ledger post --kind request_status --ref REQUEST_ID --status accepted|declined|done [--reason TEXT] [--commit SHA]
       ambit ledger post --kind acknowledge --ref RECORD_ID --reason TEXT
       ambit ledger observe --source scope|deliverables|drift --node ID [--base REF] [--worktree PATH] [--by WHO]
       ambit ledger list [--node ID]
       any post also takes [--actor NAME] [--role NAME] [--milestone ID]
`

// cmdLedger appends evidence to the committed ledger (.arch/ledger/) from a script or CI job,
// or lists it. CI records a verify run with the command, the commit and the result; commit the
// new file (or let the job push it) so the evidence is shared. Evidence is stored, not judged.
func cmdLedger(dir string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, ledgerUsage)
		return 1
	}
	known := map[string]bool{"kind": true, "node": true, "from": true, "to": true, "status": true, "command": true, "result": true, "commit": true, "by": true, "severity": true, "text": true, "location": true, "verdict": true,
		"source": true, "state": true, "reason": true, "range": true, "artifact": true, "paths": true, "branch": true, "observation-ids": true, "ref": true,
		"actor": true, "role": true, "milestone": true, "base": true, "worktree": true}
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
	// Records posted from a shell are stamped "cli:" so a reader can tell them from evidence
	// ambit produced itself (run_verify). Anyone with a shell can still post one: the ledger
	// is evidence, not a security boundary.
	by := "cli:" + strings.TrimPrefix(flags["by"], "cli:")
	if flags["by"] == "" {
		by = "cli"
	}
	switch args[0] {
	case "list":
		recs, err := idx.ReadLedger(core.NodeID(flags["node"]))
		if err != nil {
			fmt.Fprintf(stderr, "ambit ledger: %v\n", err)
			return 1
		}
		for _, r := range recs {
			fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", r.ID, r.Kind, r.NodeID, firstNonEmpty(r.State, r.Result, r.Verdict, r.Severity, r.Status))
		}
		return 0
	case "observe":
		rec, err := idx.Observe(core.ObserveOptions{Root: dir, FilesDir: flags["worktree"], NodeID: core.NodeID(flags["node"]), Source: flags["source"], Base: flags["base"], By: by})
		if err != nil {
			fmt.Fprintf(stderr, "ambit ledger: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", rec.ID, rec.Source, rec.State)
		return 0
	case "post":
		kind := core.LedgerKind(flags["kind"])
		rec := core.LedgerRecord{Kind: kind, NodeID: core.NodeID(flags["node"]), By: by, Commit: flags["commit"],
			Actor: flags["actor"], Role: flags["role"], Milestone: flags["milestone"], Artifact: flags["artifact"]}
		if kind == core.LedgerObservation || kind == core.LedgerVerifyRun {
			// Posted from a shell or a CI job: not produced by ambit, not an agent session.
			rec.Origin = core.OriginCI
		}
		if r := flags["range"]; r != "" {
			base, head, ok := strings.Cut(r, "..")
			if !ok || base == "" || head == "" {
				fmt.Fprintln(stderr, "ambit ledger: --range must be BASE..HEAD")
				return 1
			}
			rec.CommitRange = &core.CommitRange{Base: base, Head: head}
		}
		switch kind {
		case core.LedgerVerifyRun:
			if flags["commit"] == "" {
				fmt.Fprintln(stderr, "ambit ledger: a verify_run must name the commit it ran against (--commit)")
				return 1
			}
			rec.Command, rec.Result = flags["command"], flags["result"]
		case core.LedgerObservation:
			if flags["commit"] == "" {
				fmt.Fprintln(stderr, "ambit ledger: an observation must name the commit it was taken at (--commit)")
				return 1
			}
			rec.Source, rec.State, rec.Command, rec.Reason = flags["source"], flags["state"], flags["command"], flags["reason"]
		case core.LedgerFinding:
			rec.Severity, rec.Text, rec.Location = flags["severity"], flags["text"], flags["location"]
		case core.LedgerReview:
			rec.Verdict = flags["verdict"]
		case core.LedgerClaim:
			rec.Text = flags["text"]
			rec.Paths = splitList(flags["paths"])
		case core.LedgerAmendment:
			rec.Text, rec.Ref = flags["text"], flags["ref"]
		case core.LedgerAcknowledge:
			rec.Ref, rec.Reason = flags["ref"], flags["reason"]
		case core.LedgerContractConfirm:
			// The commit is the only input; ambit stamps the contract hash.
		case core.LedgerChangeRequest:
			rec.From, rec.To, rec.Text = core.NodeID(flags["from"]), core.NodeID(flags["to"]), flags["text"]
			rec.Paths = splitList(flags["paths"])
		case core.LedgerRequestStatus:
			rec.Ref, rec.Status, rec.Reason = flags["ref"], flags["status"], flags["reason"]
		case core.LedgerMerge:
			rec.Branch = flags["branch"]
			rec.ObservationIDs = splitList(flags["observation-ids"])
			if len(rec.ObservationIDs) == 0 {
				ids, err := observeRepo(idx, dir, rec, by)
				if err != nil {
					fmt.Fprintf(stderr, "ambit ledger: %v\n", err)
					return 1
				}
				rec.ObservationIDs = ids
			}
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

// observeRepo runs the repo_verify commands from config.json at the merge commit and records
// each as a repo observation, returning their ids. With no repo_verify it records one
// not_configured observation, so a merge never looks verified when nothing was run.
func observeRepo(idx *core.Index, dir string, merge core.LedgerRecord, by string) ([]string, error) {
	if merge.Commit == "" {
		return nil, fmt.Errorf("a merge must name the merge commit (--commit)")
	}
	obs, err := idx.ObserveRepo(dir, merge.NodeID, merge.Commit, by)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(obs))
	for i, o := range obs {
		ids[i] = o.ID
	}
	return ids, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
