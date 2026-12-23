package core

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStalenessScopeDiffIgnoresWhitespaceAndOtherPaths(t *testing.T) {
	_, dir := planRepo(t)
	base := commitFile(t, dir, "svc/a.go", "package a\n\nfunc A() {}\n", "a")
	scope := []string{"svc/**"}

	if st := stalenessOf(dir, base, false, "", scope); st.Stale || st.Unbound {
		t.Fatalf("nothing changed: %+v", st)
	}
	if st := stalenessOf(dir, "", false, "", scope); !st.Unbound || st.Stale {
		t.Fatalf("a record with no commit is unbound, not stale: %+v", st)
	}
	commitFile(t, dir, "docs/x.md", "x", "outside scope")
	if st := stalenessOf(dir, base, false, "", scope); st.Stale {
		t.Fatalf("a change outside scope is not stale: %+v", st)
	}
	writeFile(t, filepath.Join(dir, "svc", "a.go"), "package a\n\n\n  func A() {}\n\n")
	if st := stalenessOf(dir, base, false, "", scope); st.Stale {
		t.Fatalf("whitespace and blank lines are not changes: %+v", st)
	}
	writeFile(t, filepath.Join(dir, "svc", "a.go"), "package a\n\nfunc A() { panic(1) }\n")
	if st := stalenessOf(dir, base, false, "", scope); !st.Stale || !strings.Contains(st.Reason, "svc/a.go") {
		t.Fatalf("a real edit to a scoped file is stale and names it: %+v", st)
	}
	writeFile(t, filepath.Join(dir, "svc", "a.go"), "package a\n\nfunc A() {}\n")
	writeFile(t, filepath.Join(dir, "svc", "new.go"), "package a\n")
	if st := stalenessOf(dir, base, false, "", scope); !st.Stale || !strings.Contains(st.Reason, "svc/new.go") {
		t.Fatalf("a new untracked scoped file is stale: %+v", st)
	}
	if st := stalenessOf(dir, "0123456789abcdef0123456789abcdef01234567", false, "", scope); !st.Stale || !strings.Contains(st.Reason, "history") {
		t.Fatalf("a commit that is gone is stale: %+v", st)
	}
	if st := stalenessOf(dir, base, false, "", nil); st.Stale {
		t.Fatalf("with no scope globs nothing can change under the record: %+v", st)
	}
}

func TestStalenessDirtyObservationComparesDiffHash(t *testing.T) {
	_, dir := planRepo(t)
	head := commitFile(t, dir, "svc/a.go", "a", "a")
	writeFile(t, filepath.Join(dir, "other.txt"), "one")
	_, h1 := worktreeState(dir)
	if st := stalenessOf(dir, head, true, h1, []string{"svc/**"}); st.Stale {
		t.Fatalf("same dirty tree: %+v", st)
	}
	writeFile(t, filepath.Join(dir, "other.txt"), "two")
	if st := stalenessOf(dir, head, true, h1, []string{"svc/**"}); !st.Stale {
		t.Fatalf("a different dirty tree: %+v", st)
	}
}

func TestAcknowledgementSuppressesStalenessUntilTheNextChange(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}})
	obsCommit := commitFile(t, dir, "svc/a.go", "a", "a")
	obs, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, Source: ObsVerify, State: CheckPass, NodeID: "svc", Command: "true", Commit: obsCommit})
	if err != nil {
		t.Fatal(err)
	}
	scope := []string{"svc/**"}
	check := func() (Staleness, *Acknowledgement) {
		all, err := idx.readLedgerLocked("")
		if err != nil {
			t.Fatal(err)
		}
		ack := acknowledgementsFor(all)[obs.ID]
		st := stalenessOf(dir, obs.Commit, obs.Dirty, obs.DiffHash, scope)
		var a *Acknowledgement
		if ack.ID != "" {
			a = &ack
		}
		applyAcknowledgement(&st, a, dir, scope)
		return st, a
	}
	commitFile(t, dir, "svc/b.go", "b", "b")
	if st, _ := check(); !st.Stale {
		t.Fatalf("stale after a scoped commit: %+v", st)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: obs.ID, By: "me", Reason: "only added a file"}); err != nil {
		t.Fatal(err)
	}
	if st, a := check(); st.Stale || a == nil || a.Reason != "only added a file" {
		t.Fatalf("acknowledged: %+v %+v", st, a)
	}
	commitFile(t, dir, "svc/c.go", "c", "c")
	if st, _ := check(); !st.Stale {
		t.Fatalf("a later scoped change raises the flag again: %+v", st)
	}
}

func TestAcknowledgementOnADirtyTreeCoversThatTree(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}})
	obsCommit := commitFile(t, dir, "svc/a.go", "a", "a")
	obs, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, Source: ObsVerify, State: CheckPass, NodeID: "svc", Command: "true", Commit: obsCommit})
	writeFile(t, filepath.Join(dir, "svc", "a.go"), "edited")
	scope := []string{"svc/**"}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: obs.ID, Reason: "wip"}); err != nil {
		t.Fatal(err)
	}
	all, _ := idx.readLedgerLocked("")
	ack := acknowledgementsFor(all)[obs.ID]
	st := stalenessOf(dir, obs.Commit, false, "", scope)
	applyAcknowledgement(&st, &ack, dir, scope)
	if st.Stale {
		t.Fatalf("the same dirty tree stays acknowledged: %+v", st)
	}
	writeFile(t, filepath.Join(dir, "svc", "a.go"), "edited again")
	st = stalenessOf(dir, obs.Commit, false, "", scope)
	applyAcknowledgement(&st, &ack, dir, scope)
	if !st.Stale {
		t.Fatalf("a different edit is not covered: %+v", st)
	}
}

func TestLatestObservationPicksNewestOfSource(t *testing.T) {
	all := []LedgerRecord{
		{ID: "1", Kind: LedgerObservation, Source: ObsScope, NodeID: "a", State: CheckFail},
		{ID: "2", Kind: LedgerObservation, Source: ObsScope, NodeID: "a", State: CheckPass},
		{ID: "3", Kind: LedgerObservation, Source: ObsDrift, NodeID: "a"},
		{ID: "4", Kind: LedgerObservation, Source: ObsScope, NodeID: "b"},
	}
	if r := latestObservation(all, "a", ObsScope); r == nil || r.ID != "2" {
		t.Fatalf("%+v", r)
	}
	if latestObservation(all, "a", ObsDeliverables) != nil {
		t.Fatal("none recorded")
	}
}
