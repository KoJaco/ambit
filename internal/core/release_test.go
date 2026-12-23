package core

import (
	"errors"
	"strings"
	"testing"
)

var doneStatus = StatusDone

func mergeRecord(t *testing.T, idx *Index, dir string, id NodeID) LedgerRecord {
	t.Helper()
	head := commitFile(t, dir, "m-"+string(id)+".txt", "x", "merge "+string(id))
	rec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerMerge, NodeID: id, Commit: head, By: "ci"})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func itemOf(t *testing.T, idx *Index, id NodeID) BuildItem {
	t.Helper()
	res, err := BuildOrder(idx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Order {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("%s not in build order", id)
	return BuildItem{}
}

func TestReleasesOnIsValidatedPersistedAndSensitive(t *testing.T) {
	idx, _ := planRepo(t)
	if _, err := idx.Create(CreateInput{ID: "bad", Name: "Bad", Type: "service", NodeExtras: NodeExtras{ReleasesOn: "later"}}); !errors.Is(err, ErrBadNodeMeta) {
		t.Fatalf("an unknown policy is refused: %v", err)
	}
	id := mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", NodeExtras: NodeExtras{ReleasesOn: " Accepted "}})
	if got := idx.Nodes[id].ReleasesOn; got != ReleasesAccepted {
		t.Fatalf("normalised: %q", got)
	}
	if got := reopen(t, idx.Dir).Nodes[id].ReleasesOn; got != ReleasesAccepted {
		t.Fatalf("persisted: %q", got)
	}
	clear := ""
	if err := idx.Update("a", UpdateInput{NodeExtrasPatch: NodeExtrasPatch{ReleasesOn: &clear}}); err != nil {
		t.Fatal(err)
	}
	if idx.Nodes["a"].ReleasesOn != "" {
		t.Fatal("an empty value returns to the derived default")
	}
}

func TestEffectiveReleasesOnDerivesFromRiskAndReview(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "plain", Name: "Plain", Type: "service"})
	mustCreate(t, idx, CreateInput{ID: "risky", Name: "Risky", Type: "service", Risk: "high"})
	mustCreate(t, idx, CreateInput{ID: "prot", Name: "Prot", Type: "service", Protected: true})
	mustCreate(t, idx, CreateInput{ID: "gated", Name: "Gated", Type: "service", NodeExtras: NodeExtras{HumanGates: []HumanGate{{Kind: GateDecision}}}})
	mustCreate(t, idx, CreateInput{ID: "rev", Name: "Rev", Type: "service", Review: "required"})
	mustCreate(t, idx, CreateInput{ID: "forced", Name: "Forced", Type: "service", Risk: "high", NodeExtras: NodeExtras{ReleasesOn: ReleasesMerged}})
	want := map[NodeID]string{"plain": ReleasesMerged, "risky": ReleasesAccepted, "prot": ReleasesAccepted, "gated": ReleasesAccepted, "rev": ReleasesAccepted, "forced": ReleasesMerged}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for id, w := range want {
		if got := effectiveReleasesOn(idx.activeMethodLocked(), idx.Nodes[id]); got != w {
			t.Errorf("%s: %s, want %s", id, got, w)
		}
	}
}

func TestMergeRecordReleasesDependentsWithoutChangingStatus(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service", Status: StatusNeedsReview})
	mustCreate(t, idx, CreateInput{ID: "child", Name: "Child", Type: "service", DependsOn: []NodeID{"base"}})
	if it := itemOf(t, idx, "child"); len(it.BlockedBy) != 1 {
		t.Fatalf("blocked before the merge: %+v", it)
	}
	rec := mergeRecord(t, idx, dir, "base")
	child, base := itemOf(t, idx, "child"), itemOf(t, idx, "base")
	if len(child.BlockedBy) != 0 {
		t.Fatalf("a merge record releases the dependent: %+v", child)
	}
	if !base.Released || base.ReleasedBy != rec.ID || base.Done || base.Status != StatusNeedsReview || base.ReleasesOn != ReleasesMerged {
		t.Fatalf("the node is released by merge but not done, status unchanged: %+v", base)
	}
	res, _ := BuildOrder(idx, "")
	inFlight := false
	for _, id := range res.InFlight {
		inFlight = inFlight || id == "base"
	}
	if !inFlight {
		t.Fatalf("a merged node awaiting acceptance is still in flight: %+v", res.InFlight)
	}
	if base.BlocksCount != 0 {
		t.Fatalf("nothing waits on a released node: %d", base.BlocksCount)
	}
}

func TestAcceptedPolicyIgnoresMergeUntilDone(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service", Risk: "high", Status: StatusNeedsReview})
	mustCreate(t, idx, CreateInput{ID: "child", Name: "Child", Type: "service", DependsOn: []NodeID{"base"}})
	mergeRecord(t, idx, dir, "base")
	if it := itemOf(t, idx, "child"); len(it.BlockedBy) != 1 {
		t.Fatalf("an accepted-policy node does not release on merge: %+v", it)
	}
	if err := idx.Update("base", UpdateInput{Status: &doneStatus}); err != nil {
		t.Fatal(err)
	}
	if it := itemOf(t, idx, "child"); len(it.BlockedBy) != 0 {
		t.Fatalf("done releases: %+v", it)
	}
	// An explicit merged overrides the risk-derived default.
	mustCreate(t, idx, CreateInput{ID: "fast", Name: "Fast", Type: "service", Risk: "high", Status: StatusNeedsReview, NodeExtras: NodeExtras{ReleasesOn: ReleasesMerged}})
	mustCreate(t, idx, CreateInput{ID: "after", Name: "After", Type: "service", DependsOn: []NodeID{"fast"}})
	mergeRecord(t, idx, dir, "fast")
	if it := itemOf(t, idx, "after"); len(it.BlockedBy) != 0 {
		t.Fatalf("explicit merged releases: %+v", it)
	}
}

func TestReleasedContainerAndRenameAndNoMergeRecords(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "lib", Name: "Lib", Type: "service", Status: StatusNeedsReview})
	mustCreate(t, idx, CreateInput{ID: "app", Name: "App", Type: "service", DependsOn: []NodeID{"lib"}})
	if it := itemOf(t, idx, "app"); len(it.BlockedBy) != 1 {
		t.Fatalf("no merge records: unchanged behaviour %+v", it)
	}
	mergeRecord(t, idx, dir, "lib")
	pid, err := idx.Stage(StageInput{Source: OpRenameNode, Ops: []StageOp{{Op: OpRenameNode, NodeID: "lib", NewID: "library"}}})
	if err != nil {
		t.Fatal(err)
	}
	acceptAllOK(t, idx, pid)
	if it := itemOf(t, idx, "app"); len(it.BlockedBy) != 0 {
		t.Fatalf("a merge record follows a rename: %+v", it)
	}
}

func TestReadinessReleaseState(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", Status: StatusNeedsReview})
	mustCreate(t, idx, CreateInput{ID: "r", Name: "R", Type: "service", Risk: "high"})
	state := func(id NodeID) ReleaseState {
		rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: id})
		if err != nil {
			t.Fatal(err)
		}
		return rd.Release
	}
	if s := state("a"); s.Policy != ReleasesMerged || s.State != "awaiting_merge" {
		t.Fatalf("%+v", s)
	}
	if s := state("r"); s.Policy != ReleasesAccepted || s.State != "awaiting_acceptance" {
		t.Fatalf("%+v", s)
	}
	rec := mergeRecord(t, idx, dir, "a")
	if s := state("a"); s.State != "released_by_merge" || s.MergeRecord != rec.ID || !strings.HasPrefix(rec.Commit, s.MergeCommit) || s.MergeCommit == "" {
		t.Fatalf("%+v", s)
	}
}

func TestReleasedNodeIsNotOfferedAsStartable(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "lib", Name: "Lib", Type: "service", Status: StatusSpecified})
	mergeRecord(t, idx, dir, "lib")
	res, _ := BuildOrder(idx, "")
	for _, id := range append(append([]NodeID{}, res.Startable...), res.ParallelSet...) {
		if id == "lib" {
			t.Fatalf("a merged node must not be started again: %+v", res)
		}
	}
}
