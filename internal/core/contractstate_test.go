package core

import (
	"strings"
	"testing"
)

func TestContractStateIntendedConfirmedStale(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) {
		in.Implementation = []string{"svc/**"}
		in.Scope = []string{"svc/**"}
		in.Contract = &NodeContract{Invariants: []string{"signs every token"}}
	})
	writeFile(t, dir+"/svc/a.go", "package svc\n")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-qm", "svc")
	head := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))

	state := func() ContractState {
		idx.mu.Lock()
		defer idx.mu.Unlock()
		all, _ := idx.readLedgerLocked("")
		return idx.contractStateLocked(idx.Nodes["svc"], all, dir)
	}
	line := func() *ReadinessLine {
		rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
		if err != nil {
			t.Fatal(err)
		}
		for i := range rd.Lines {
			if rd.Lines[i].Kind == LineContract {
				return &rd.Lines[i]
			}
		}
		return nil
	}
	if s := state(); s.State != ContractIntended {
		t.Fatalf("no confirm: %+v", s)
	}
	if l := line(); l == nil || l.Detail != ContractIntended || l.State != CheckPass {
		t.Fatalf("an intended contract is a warning, never a failure: %+v", l)
	}
	if b, _ := idx.Brief("svc"); !strings.Contains(b, "intended, not yet in code") {
		t.Fatalf("brief:\n%s", b)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerContractConfirm, NodeID: "svc"}); err == nil {
		t.Fatal("a confirm names its commit")
	}
	rec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerContractConfirm, NodeID: "svc", Commit: head, Artifact: "forged"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Artifact == "forged" || rec.Artifact == "" {
		t.Fatalf("ambit stamps the hash: %q", rec.Artifact)
	}
	if s := state(); s.State != ContractConfirmed {
		t.Fatalf("confirmed: %+v", s)
	}
	if b, _ := idx.Brief("svc"); !strings.Contains(b, "confirmed in code at") {
		t.Fatalf("brief:\n%s", b)
	}

	// Editing a scope file after the confirm makes it stale; acknowledging clears the warning.
	writeFile(t, dir+"/svc/a.go", "package svc\n\nfunc Sign() {}\n")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-qm", "edit")
	if s := state(); s.State != ContractStale {
		t.Fatalf("stale: %+v", s)
	}
	l := line()
	if l == nil || !l.Staleness.Stale {
		t.Fatalf("%+v", l)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: l.RecordID, Reason: "no contract impact"}); err != nil {
		t.Fatal(err)
	}
	if l := line(); l == nil || l.Staleness.Stale {
		t.Fatalf("acknowledged: %+v", l)
	}

	// Changing the contract makes it intended again, whatever was confirmed.
	idx2 := idx
	if err := idx2.Update("svc", UpdateInput{Contract: &NodeContract{Invariants: []string{"signs every token", "rejects expired"}}}); err != nil {
		t.Fatal(err)
	}
	if s := state(); s.State != ContractIntended {
		t.Fatalf("edited contract: %+v", s)
	}
}
