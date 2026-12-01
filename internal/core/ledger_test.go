package core

import (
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
	err = idx.SetStatusWithLedger("svc", StatusDone, "", "human")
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
	if err := idx.SetStatusWithLedger("svc", StatusDone, "shipping hotfix, finding tracked in #12", "korij"); err != nil {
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
	err := idx.SetStatusWithLedger("svc", StatusDone, "", "h")
	if !errors.Is(err, ErrLedgerGate) || !strings.Contains(err.Error(), "fail") || !strings.Contains(err.Error(), "review") {
		t.Fatalf("%v", err)
	}
	idx.AppendLedger(LedgerRecord{Kind: LedgerVerifyRun, NodeID: "svc", Command: "true", Result: VerifyPassed})
	idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "reviewer", Commit: "abc"})
	if err := idx.SetStatusWithLedger("svc", StatusDone, "", "h"); err != nil {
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
	if strings.Contains(b, "Open evidence") {
		t.Fatal("no section when nothing is open")
	}
	f, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "double refund", Location: "pay.go:9"})
	d, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, Question: "retry model?", Affects: []NodeID{"svc"}})
	b, _ = idx.Brief("svc")
	for _, want := range []string{"Open evidence", f.ID, "pay.go:9", d.ID, "do not guess"} {
		if !strings.Contains(b, want) {
			t.Fatalf("brief missing %q:\n%s", want, b)
		}
	}
}
