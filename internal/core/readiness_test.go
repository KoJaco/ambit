package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func lineOf(rd Readiness, kind, name string) *ReadinessLine {
	for i := range rd.Lines {
		if rd.Lines[i].Kind == kind && rd.Lines[i].Name == name {
			return &rd.Lines[i]
		}
	}
	return nil
}

func TestReadinessWithNoEvidenceListsEverythingMissing(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) {
		in.Scope = []string{"svc/**"}
		in.Verify = []string{"true"}
	})
	rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{LineScope, LineDeliverables, LineDrift} {
		if l := lineOf(rd, k, ""); l == nil || l.State != ReadinessMissing {
			t.Fatalf("%s should be missing: %+v", k, l)
		}
	}
	if l := lineOf(rd, LineVerify, "true"); l == nil || l.State != ReadinessMissing {
		t.Fatalf("verify should be missing: %+v", l)
	}
	joined := strings.Join(rd.Unmet, "\n")
	if !strings.Contains(joined, "scope") || !strings.Contains(joined, "verify true") {
		t.Fatalf("unmet should name what is missing:\n%s", joined)
	}
	if len(rd.DoneBlockers) == 0 {
		t.Fatalf("the unrun verify command blocks done: %v", rd.DoneBlockers)
	}
	if _, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "ghost"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown node: %v", err)
	}
}

func TestReadinessShowsEvidenceStaleThenAcknowledgedThenStaleAgain(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) {
		in.Scope = []string{"svc/**"}
		in.Verify = []string{"true"}
	})
	commitFile(t, dir, "svc/a.go", "package a\n", "a")
	rep, err := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.RecordVerifyRun(rep, "t"); err != nil {
		t.Fatal(err)
	}
	read := func() Readiness {
		rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
		if err != nil {
			t.Fatal(err)
		}
		return rd
	}
	rd := read()
	l := lineOf(rd, LineVerify, "true")
	if l == nil || l.State != CheckPass || l.Commit == "" || l.Staleness.Stale || l.Unbound {
		t.Fatalf("a fresh pass: %+v", l)
	}
	commitFile(t, dir, "svc/b.go", "package a\n", "b")
	rd = read()
	l = lineOf(rd, LineVerify, "true")
	if !l.Staleness.Stale || !strings.Contains(l.Staleness.Reason, "svc/b.go") {
		t.Fatalf("stale after a scoped commit: %+v", l)
	}
	if !strings.Contains(strings.Join(rd.Unmet, "\n"), "stale") {
		t.Fatalf("stale shows in unmet: %v", rd.Unmet)
	}
	if len(rd.DoneBlockers) != 0 {
		t.Fatalf("stale never blocks done: %v", rd.DoneBlockers)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: l.RecordID, By: "me", Reason: "only a new file"}); err != nil {
		t.Fatal(err)
	}
	rd = read()
	l = lineOf(rd, LineVerify, "true")
	if l.Staleness.Stale || l.Acknowledged == nil || l.Acknowledged.Reason != "only a new file" {
		t.Fatalf("acknowledged: %+v", l)
	}
	for _, u := range rd.Unmet {
		if strings.Contains(u, "stale") {
			t.Fatalf("acknowledged staleness is not unmet: %v", rd.Unmet)
		}
	}
	commitFile(t, dir, "svc/c.go", "package a\n", "c")
	if l = lineOf(read(), LineVerify, "true"); !l.Staleness.Stale {
		t.Fatalf("stale again after the next change: %+v", l)
	}
}

func TestReadinessFailureIsNeverSuppressedByAcknowledge(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"false"} })
	rep, _ := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	recs, err := idx.RecordVerifyRun(rep, "t")
	if err != nil || len(recs) == 0 {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: recs[0].ID, Reason: "known"}); err != nil {
		t.Fatal(err)
	}
	rd, _ := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if l := lineOf(rd, LineVerify, "false"); l == nil || l.State != CheckFail {
		t.Fatalf("%+v", l)
	}
	if !strings.Contains(strings.Join(rd.Unmet, "\n"), "verify false: failed") {
		t.Fatalf("a failure stays unmet: %v", rd.Unmet)
	}
}

func TestReadinessSchemaOneVerifyRunIsUnbound(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"} })
	writeFile(t, filepath.Join(dir, ".arch", "ledger", "svc", "20200101T000000.000001Z-verify_run-old00001.json"),
		`{"schema":1,"id":"20200101T000000.000001Z-verify_run-old00001","kind":"verify_run","node_id":"svc","at":"2020-01-01T00:00:00.000001Z","command":"true","result":"passed"}`)
	rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	l := lineOf(rd, LineVerify, "true")
	if l == nil || l.State != CheckPass || !l.Unbound || l.Staleness.Stale {
		t.Fatalf("a schema-1 run has no commit: it shows as unbound, not stale: %+v", l)
	}
}

func TestReadinessScopeObservationIsReadFromTheLedger(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Scope = []string{"svc/**"} })
	commitFile(t, dir, "svc/a.go", "a", "a")
	if _, err := idx.Observe(ObserveOptions{Root: dir, NodeID: "svc", Source: ObsDrift, By: "t"}); err != nil {
		t.Fatal(err)
	}
	rd, _ := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if l := lineOf(rd, LineDrift, ""); l == nil || l.State == ReadinessMissing || l.Commit == "" {
		t.Fatalf("an observation records and shows: %+v", l)
	}
	if l := lineOf(rd, LineScope, ""); l == nil || l.State != ReadinessMissing {
		t.Fatalf("scope was not observed: %+v", l)
	}
}

func TestReadinessFollowsRenames(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"} })
	rep, _ := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if _, err := idx.RecordVerifyRun(rep, "t"); err != nil {
		t.Fatal(err)
	}
	pid, err := idx.Stage(StageInput{Source: OpRenameNode, Ops: []StageOp{{Op: OpRenameNode, NodeID: "svc", NewID: "service"}}})
	if err != nil {
		t.Fatal(err)
	}
	acceptAllOK(t, idx, pid)
	rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "service"})
	if err != nil {
		t.Fatal(err)
	}
	if l := lineOf(rd, LineVerify, "true"); l == nil || l.State != CheckPass {
		t.Fatalf("a renamed node keeps its evidence: %+v", l)
	}
}

func TestReadinessDoneBlockersMatchTheGateAndMaySetMatchesIt(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) {
		in.NodeExtras = NodeExtras{Milestones: []Milestone{{ID: "m1", Status: "in_progress"}}}
	})
	rd, _ := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if !rd.MaySet.Partial || rd.MaySet.FinishStatus != string(StatusNeedsReview) {
		t.Fatalf("open milestones finish at needs_review: %+v", rd.MaySet)
	}
	if err := idx.UpdateStatusGated("svc", StatusDone); !errors.Is(err, ErrCompletionGate) {
		t.Fatalf("the gate agrees: %v", err)
	}
	if err := idx.UpdateStatusGated("svc", StatusNeedsReview); err != nil {
		t.Fatalf("and allows what readiness says: %v", err)
	}
	all := []Milestone{{ID: "m1", Status: MilestoneDone}}
	if err := idx.Update("svc", UpdateInput{NodeExtrasPatch: NodeExtrasPatch{Milestones: &all}}); err != nil {
		t.Fatal(err)
	}
	rd, _ = idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if rd.MaySet.FinishStatus != string(StatusDone) || rd.MaySet.Partial {
		t.Fatalf("%+v", rd.MaySet)
	}
	if err := idx.UpdateStatusGated("svc", StatusDone); err != nil {
		t.Fatalf("the gate allows done: %v", err)
	}
	blockers, _ := idx.DoneBlockersFor("svc")
	if strings.Join(blockers, "|") != strings.Join(rd.DoneBlockers, "|") {
		t.Fatalf("one answer: %v vs %v", blockers, rd.DoneBlockers)
	}
}
