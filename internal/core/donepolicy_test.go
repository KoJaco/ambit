package core

import (
	"errors"
	"strings"
	"testing"
)

// doneRepo is a high-risk node "svc" in needs_review with one commit by implementer-1.
func doneRepo(t *testing.T) (*Index, string) {
	t.Helper()
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Risk: "high", Scope: []string{"svc/**"}, Status: StatusNeedsReview})
	mustCreate(t, idx, CreateInput{ID: "after", Name: "After", Type: "service", DependsOn: []NodeID{"svc"}})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")
	commitFile(t, dir, "svc/a.go", "a", "add a\n\nAmbit-Node: svc\nAmbit-Actor: implementer-1")
	return idx, dir
}

func review(t *testing.T, idx *Index, actor string) {
	t.Helper()
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "r", Actor: actor, Role: "architect"}); err != nil {
		t.Fatal(err)
	}
}

func passScope(t *testing.T, idx *Index, dir string) {
	t.Helper()
	head := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsScope, State: CheckPass, Commit: head, Actor: "ci"}); err != nil {
		t.Fatal(err)
	}
}

func TestDonePolicyIsOffByDefaultAndPersists(t *testing.T) {
	idx, dir := doneRepo(t)
	if idx.DonePolicyNow().ArchitectMayMarkDone {
		t.Fatal("off by default")
	}
	if err := idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true}); err != nil {
		t.Fatal(err)
	}
	if !reopen(t, dir).DonePolicyNow().ArchitectMayMarkDone {
		t.Fatal("persisted")
	}
	if err := idx.SetDonePolicy(DonePolicy{}); err != nil {
		t.Fatal(err)
	}
	if reopen(t, dir).DonePolicyNow().ArchitectMayMarkDone {
		t.Fatal("turned off")
	}
}

func TestImplementerAndArchitectWithoutPolicyKeepTodaysRules(t *testing.T) {
	idx, _ := doneRepo(t)
	review(t, idx, "reviewer-2")
	for _, role := range []string{"implementer", "architect", ""} {
		err := idx.UpdateStatusAs("svc", StatusDone, StatusCaller{Role: role, Actor: role})
		if !errors.Is(err, ErrCompletionGate) {
			t.Fatalf("%q: a high-risk node is not an agent's to mark done: %v", role, err)
		}
	}
	// A low-risk node an implementer finishes stays allowed, unless it releases on acceptance.
	mustCreate(t, idx, CreateInput{ID: "easy", Name: "Easy", Type: "service"})
	if err := idx.UpdateStatusAs("easy", StatusDone, StatusCaller{Role: "implementer"}); err != nil {
		t.Fatalf("low risk: %v", err)
	}
	mustCreate(t, idx, CreateInput{ID: "strict", Name: "Strict", Type: "service", NodeExtras: NodeExtras{ReleasesOn: ReleasesAccepted}})
	if err := idx.UpdateStatusAs("strict", StatusDone, StatusCaller{Role: "implementer"}); !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "releases on acceptance") {
		t.Fatalf("an accepted-release node is the architect's to accept: %v", err)
	}
	if err := idx.UpdateStatusAs("strict", StatusDone, StatusCaller{Role: "architect"}); err != nil {
		t.Fatalf("architect without the policy follows the completion policy: %v", err)
	}
}

func TestArchitectMarksDoneOnlyWithPolicyAndADifferentReviewer(t *testing.T) {
	idx, dir := doneRepo(t)
	passScope(t, idx, dir)
	if err := idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true}); err != nil {
		t.Fatal(err)
	}
	arch := StatusCaller{Role: "architect", Actor: "architect"}

	err := idx.UpdateStatusAs("svc", StatusDone, arch)
	if !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "review") {
		t.Fatalf("no review yet: %v", err)
	}
	if err := idx.UpdateStatusAs("svc", StatusDone, StatusCaller{Role: "implementer", Actor: "implementer-1"}); !errors.Is(err, ErrCompletionGate) {
		t.Fatalf("the policy never lets an implementer mark done: %v", err)
	}

	review(t, idx, "implementer-1")
	err = idx.UpdateStatusAs("svc", StatusDone, arch)
	if !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "also committed") {
		t.Fatalf("self-review: %v", err)
	}

	review(t, idx, "")
	err = idx.UpdateStatusAs("svc", StatusDone, arch)
	if !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "no actor") {
		t.Fatalf("an unattributed review does not count: %v", err)
	}

	review(t, idx, "reviewer-2")
	if err := idx.UpdateStatusAs("svc", StatusDone, arch); err != nil {
		t.Fatalf("different reviewer: %v", err)
	}
	if idx.Nodes["svc"].Status != StatusDone {
		t.Fatal("status")
	}
}

func TestArchitectDoneRefusesFailedEvidenceMissingVerifyAndWrongStatus(t *testing.T) {
	idx, dir := doneRepo(t)
	if err := idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true}); err != nil {
		t.Fatal(err)
	}
	arch := StatusCaller{Role: "architect", Actor: "architect"}
	review(t, idx, "reviewer-2")

	// A failed scope observation blocks, whatever the review says.
	head := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsScope, State: CheckFail, Commit: head, Actor: "ci", Reason: "outside scope"}); err != nil {
		t.Fatal(err)
	}
	err := idx.UpdateStatusAs("svc", StatusDone, arch)
	if !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "scope") || !strings.Contains(err.Error(), "fail") {
		t.Fatalf("failed evidence: %v", err)
	}

	mustCreate(t, idx, CreateInput{ID: "early", Name: "Early", Type: "service", Risk: "high"})
	if err := idx.UpdateStatusAs("early", StatusDone, arch); !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "must be needs_review") {
		t.Fatalf("not yet in review: %v", err)
	}
}

func TestMergedHighRiskNodeAwaitsAcceptanceUntilArchitectDone(t *testing.T) {
	idx, dir := doneRepo(t)
	if err := idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true}); err != nil {
		t.Fatal(err)
	}
	mergeRecord(t, idx, dir, "svc")
	passScope(t, idx, dir)
	if it := itemOf(t, idx, "after"); len(it.BlockedBy) != 1 {
		t.Fatalf("a high-risk node releases on acceptance: %+v", it)
	}
	review(t, idx, "reviewer-2")
	if err := idx.UpdateStatusAs("svc", StatusDone, StatusCaller{Role: "architect", Actor: "architect"}); err != nil {
		t.Fatal(err)
	}
	if it := itemOf(t, idx, "after"); len(it.BlockedBy) != 0 {
		t.Fatalf("done releases the dependent: %+v", it)
	}
}

func TestArchitectDoneRefusesWhenCommittersAreUnknownOrReviewMissing(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	// Medium risk, protected: releases on acceptance but review is not required by the ledger gate.
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Protected: true, Scope: []string{"svc/**"}, Status: StatusNeedsReview})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")
	commitFile(t, dir, "svc/a.go", "a", "add a\n\nAmbit-Node: svc") // no Ambit-Actor
	if err := idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true}); err != nil {
		t.Fatal(err)
	}
	passScope(t, idx, dir)
	arch := StatusCaller{Role: "architect", Actor: "architect"}
	err := idx.UpdateStatusAs("svc", StatusDone, arch)
	if err == nil || !strings.Contains(err.Error(), "no review is recorded") || !strings.Contains(err.Error(), "cannot tell who committed") {
		t.Fatalf("no review and unknown committers must both be said: %v", err)
	}
	review(t, idx, "someone")
	if err := idx.UpdateStatusAs("svc", StatusDone, arch); err == nil || !strings.Contains(err.Error(), "cannot tell who committed") {
		t.Fatalf("an unattributed commit leaves committers unknown: %v", err)
	}
}

func TestMultipleActorTrailersAreSplit(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Risk: "high", Scope: []string{"svc/**"}, Status: StatusNeedsReview})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")
	commitFile(t, dir, "svc/a.go", "a", "add a\n\nAmbit-Node: svc\nAmbit-Actor: a\nAmbit-Actor: b")
	idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true})
	passScope(t, idx, dir)
	review(t, idx, "a")
	if err := idx.UpdateStatusAs("svc", StatusDone, StatusCaller{Role: "architect"}); err == nil || !strings.Contains(err.Error(), "also committed") {
		t.Fatalf("%v", err)
	}
}

func TestAcceptedReleaseNodeAdviceIsNeedsReview(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "p", Name: "P", Type: "service", Protected: true})
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if a := completionAdviceFor(idx.activeMethodLocked(), idx.Nodes["p"]); a.FinishStatus != string(StatusNeedsReview) {
		t.Fatalf("%+v", a)
	}
}

func TestInboxIsSafeAgainstConcurrentCreates(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service"})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20; i++ {
			idx.Create(CreateInput{ID: NodeID("n" + string(rune('a'+i))), Name: "N", Type: "service"})
		}
	}()
	for i := 0; i < 20; i++ {
		if _, err := idx.Inbox(InboxOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	<-done
}
