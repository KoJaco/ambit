package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func ledgerNode(t *testing.T, extra func(*CreateInput)) (*Index, string) {
	t.Helper()
	idx, dir := planRepo(t)
	in := CreateInput{ID: "svc", Name: "Svc", Type: "service"}
	if extra != nil {
		extra(&in)
	}
	mustCreate(t, idx, in)
	return idx, dir
}

func TestLedgerAppendValidatesAndReads(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	bad := []LedgerRecord{
		{Kind: "nope", NodeID: "svc"},
		{Kind: LedgerReview, NodeID: "svc", Verdict: "meh", By: "r"},
		{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove},
		{Kind: LedgerFinding, NodeID: "svc", Severity: "huge", Text: "x"},
		{Kind: LedgerFinding, NodeID: "ghost", Severity: SeverityMinor, Text: "x"},
		{Kind: LedgerFindingStatus, Ref: "x", Status: FindingWaived},
		{Kind: LedgerChangeNote, Paths: []string{"go.mod"}, Reason: "r"},
		{Kind: LedgerVerifyRun, NodeID: "svc", Result: "weird", Command: "x"},
	}
	for i, r := range bad {
		if _, err := idx.AppendLedger(r); !errors.Is(err, ErrLedger) {
			t.Fatalf("case %d should be rejected: %v", i, err)
		}
	}
	f, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "double refund", Location: "a.go:3"})
	if err != nil || f.ID == "" || f.Schema != LedgerSchema {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".arch", "ledger", "svc", f.ID+".json")); err != nil {
		t.Fatal(err)
	}
	recs, err := idx.ReadLedger("svc")
	if err != nil || len(recs) != 1 || recs[0].ID != f.ID {
		t.Fatalf("%+v %v", recs, err)
	}
	if _, err := idx.ReadLedger("../x"); !errors.Is(err, ErrLedger) {
		t.Fatalf("path traversal must be rejected: %v", err)
	}
}

func TestLedgerConcurrentWritersAddDistinctFiles(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMinor, Text: "n"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	recs, _ := idx.ReadLedger("svc")
	if len(recs) != 20 {
		t.Fatalf("got %d", len(recs))
	}
}

func TestLedgerFindingLifecycle(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	f, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "deadlock"})
	sum, _ := idx.LedgerSummaryFor("svc")
	if len(sum.OpenFindings) != 1 {
		t.Fatalf("%+v", sum)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: f.ID, Status: FindingResolved, By: "dev"}); err != nil {
		t.Fatal(err)
	}
	sum, _ = idx.LedgerSummaryFor("svc")
	if len(sum.OpenFindings) != 0 {
		t.Fatalf("resolved finding stays open: %+v", sum)
	}
	// Reopening is a new record, last write wins.
	idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: f.ID, Status: FindingOpen})
	sum, _ = idx.LedgerSummaryFor("svc")
	if len(sum.OpenFindings) != 1 {
		t.Fatalf("%+v", sum)
	}
}

func TestDoneGateRefusesOpenBlockerAndDecision(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	f, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "deadlock"})
	// A major finding does not block.
	idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMajor, Text: "slow"})
	err := idx.UpdateStatusGated("svc", StatusDone)
	if !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), f.ID) {
		t.Fatalf("agent path: %v", err)
	}
	err = humanDone(idx, "", "human")
	if !errors.Is(err, ErrLedgerGate) || !strings.Contains(err.Error(), f.ID) {
		t.Fatalf("human path: %v", err)
	}
	idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: f.ID, Status: FindingResolved})
	d, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, Question: "resume model?", Affects: []NodeID{"svc"}})
	if err := idx.UpdateStatusGated("svc", StatusDone); !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), d.ID) {
		t.Fatalf("unanswered decision: %v", err)
	}
	idx.AppendLedger(LedgerRecord{Kind: LedgerDecisionAnswer, Ref: d.ID, Answer: "resume protocol", By: "owner"})
	if err := idx.UpdateStatusGated("svc", StatusDone); err != nil {
		t.Fatal(err)
	}
}

func TestHumanOverrideIsRecorded(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "x"})
	if err := humanDone(idx, "shipping hotfix, finding tracked in #12", "korij"); err != nil {
		t.Fatal(err)
	}
	n, _ := idx.Node("svc")
	if n.Status != StatusDone {
		t.Fatal(n.Status)
	}
	recs, _ := idx.ReadLedger("svc")
	var override *LedgerRecord
	for i := range recs {
		if recs[i].Kind == LedgerOverride {
			override = &recs[i]
		}
	}
	if override == nil || override.By != "korij" || !strings.Contains(override.Text, "blocker") {
		t.Fatalf("override not recorded: %+v", recs)
	}
}

func TestDoneGateNeedsPassingVerifyEvidence(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"} })
	if err := idx.UpdateStatusGated("svc", StatusDone); !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "not_run") {
		t.Fatalf("no verify record: %v", err)
	}
	rep, err := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if recs, err := idx.RecordVerifyRun(rep, "agent"); err != nil || len(recs) != 1 || recs[0].Result != VerifyPassed {
		t.Fatalf("%+v %v", recs, err)
	}
	if err := idx.UpdateStatusGated("svc", StatusDone); err != nil {
		t.Fatal(err)
	}
}

func TestDoneGateFailedVerifyAndReviewRequirement(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"}; in.Review = ReviewRequired })
	idx.AppendLedger(LedgerRecord{Kind: LedgerVerifyRun, NodeID: "svc", Command: "true", Result: VerifyFailed})
	err := humanDone(idx, "", "h")
	if !errors.Is(err, ErrLedgerGate) || !strings.Contains(err.Error(), "fail") || !strings.Contains(err.Error(), "review") {
		t.Fatalf("%v", err)
	}
	idx.AppendLedger(LedgerRecord{Kind: LedgerVerifyRun, NodeID: "svc", Command: "true", Result: VerifyPassed})
	idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "reviewer", Commit: "abc"})
	if err := humanDone(idx, "", "h"); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerSurvivesUnknownFieldsAndJunk(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	d := filepath.Join(dir, ".arch", "ledger", "svc")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "junk.json"), []byte("{not json"), 0o644)
	os.WriteFile(filepath.Join(d, "future.json"), []byte(`{"schema":9,"id":"20990101T000000Z-finding-aaaa","kind":"finding","node_id":"svc","at":"2099-01-01T00:00:00Z","severity":"major","text":"t","new_field":1}`), 0o644)
	sum, err := idx.LedgerSummaryFor("svc")
	if err != nil || len(sum.OpenFindings) != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
}

func TestBriefListsOpenEvidence(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	b, _ := idx.Brief("svc")
	if strings.Contains(b, "Evidence status") {
		t.Fatal("no section when nothing blocks")
	}
	f, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "double refund", Location: "pay.go:9"})
	d, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, Question: "retry model?", Affects: []NodeID{"svc"}})
	b, _ = idx.Brief("svc")
	for _, want := range []string{"Evidence status", f.ID, "pay.go:9", d.ID, "do not guess"} {
		if !strings.Contains(b, want) {
			t.Fatalf("brief missing %q:\n%s", want, b)
		}
	}
}

func contextBG() context.Context { return context.Background() }

func humanDone(idx *Index, override, by string) error {
	done := StatusDone
	return idx.UpdateGated("svc", UpdateInput{Status: &done}, override, by)
}

func TestUpdateGatedOnlyGatesRealTransitionAndJudgesNewSettings(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"}; in.Status = StatusDone })
	// Already done: editing other fields is never gated, even with no verify evidence.
	name := "Renamed"
	if err := idx.UpdateGated("svc", UpdateInput{Name: &name, Status: ptr(StatusDone)}, "", "ui"); err != nil {
		t.Fatalf("saving a done node: %v", err)
	}
	// Reopen, then going to done is judged against the verify list in the same request.
	idx.Update("svc", UpdateInput{Status: ptr(StatusInProgress)})
	if err := humanDone(idx, "", "ui"); !errors.Is(err, ErrLedgerGate) {
		t.Fatalf("no verify evidence: %v", err)
	}
	none := []string{}
	if err := idx.UpdateGated("svc", UpdateInput{Status: ptr(StatusDone), Verify: &none}, "", "ui"); err != nil {
		t.Fatalf("clearing verify in the same request removes that blocker: %v", err)
	}
	idx.Update("svc", UpdateInput{Status: ptr(StatusInProgress)})
	newCmd := []string{"echo new"}
	idx.RecordVerifyRun(VerifyReport{NodeID: "svc", Results: []VerifyResult{{Command: "true", Status: VerifyPassed}}}, "t")
	if err := idx.UpdateGated("svc", UpdateInput{Status: ptr(StatusDone), Verify: &newCmd}, "", "ui"); !errors.Is(err, ErrLedgerGate) {
		t.Fatalf("a new unverified command must block: %v", err)
	}
}

func TestOverrideNotRecordedWhenUpdateFails(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "x"})
	badType := ""
	err := idx.UpdateGated("svc", UpdateInput{Status: ptr(StatusDone), Type: &badType}, "because", "ui")
	if err == nil {
		t.Fatal("update should fail")
	}
	recs, _ := idx.ReadLedger("svc")
	for _, r := range recs {
		if r.Kind == LedgerOverride {
			t.Fatalf("override recorded for a status change that did not happen: %+v", r)
		}
	}
}

func TestClosingRecordsValidatesRefAndSurvivesDeletedNode(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	f, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMinor, Text: "x"})
	d, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, Question: "q", Affects: []NodeID{"svc"}})
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: "nope", Status: FindingResolved}); !errors.Is(err, ErrLedger) {
		t.Fatalf("dangling ref: %v", err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: d.ID, Status: FindingResolved}); !errors.Is(err, ErrLedger) {
		t.Fatalf("ref of the wrong kind: %v", err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerDecisionAnswer, Ref: f.ID, Answer: "a"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("ref of the wrong kind: %v", err)
	}
	// A client-supplied node_id on a closing record is ignored: it takes the target's.
	rec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: f.ID, Status: FindingResolved, NodeID: "elsewhere"})
	if err != nil || rec.NodeID != "svc" {
		t.Fatalf("%+v %v", rec, err)
	}
	if err := idx.Delete("svc"); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerDecisionAnswer, Ref: d.ID, Answer: "a", By: "o"}); err != nil {
		t.Fatalf("a deleted node's decision must still be answerable: %v", err)
	}
	g, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, Severity: SeverityMinor, Text: "orphan"})
	_ = g
}

func TestLongNodeIDsGetLedgerRecords(t *testing.T) {
	idx, _ := planRepo(t)
	long := strings.Repeat("a", 100)
	mustCreate(t, idx, CreateInput{ID: NodeID(long[:60]), Name: "x", Type: "service"})
	id, err := idx.Create(CreateInput{Name: strings.Repeat("word ", 30), Type: "service"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: id, Severity: SeverityMinor, Text: "x"}); err != nil {
		t.Fatalf("id %q (%d chars): %v", id, len(id), err)
	}
}
