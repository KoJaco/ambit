package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextSyncFindingMarksTextStaleUntilTextChanges(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Spec = "enqueue caption on webhook" })
	f, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMajor, Text: "resume protocol replaced enqueue caption", TextSync: true})
	if err != nil || f.TextHashes["svc"] == "" {
		t.Fatalf("%+v %v", f, err)
	}
	sum, _ := idx.LedgerSummaryFor("svc")
	if len(sum.TextStale) != 1 {
		t.Fatalf("stale text must show: %+v", sum)
	}
	res, _ := CheckModel(idx, CheckModelOptions{AllRules: true})
	found := false
	for _, fd := range res.Findings {
		found = found || (fd.Rule == RuleTextStale && fd.NodeID == "svc")
	}
	if !found {
		t.Fatalf("lint finding missing: %+v", res.Findings)
	}
	if b, _ := idx.Brief("svc"); !strings.Contains(b, "out of date") {
		t.Fatalf("brief must warn: %s", b)
	}
	// Editing the spec clears it.
	spec := "resume the job on webhook"
	if err := idx.Update("svc", UpdateInput{Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	sum, _ = idx.LedgerSummaryFor("svc")
	if len(sum.TextStale) != 0 {
		t.Fatalf("a spec change clears the debt: %+v", sum)
	}
}

func TestTextSyncResolvedFindingAndDecisionAnswer(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Spec = "old" })
	f, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMinor, Text: "x", TextSync: true})
	idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: f.ID, Status: FindingWaived, Reason: "text is fine"})
	if sum, _ := idx.LedgerSummaryFor("svc"); len(sum.TextStale) != 0 {
		t.Fatalf("a waived finding no longer makes text stale: %+v", sum)
	}
	d, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, Question: "retry model?", Affects: []NodeID{"svc"}})
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerDecisionAnswer, Ref: d.ID, Answer: "resume", By: "owner", TextSync: true}); err != nil {
		t.Fatal(err)
	}
	if sum, _ := idx.LedgerSummaryFor("svc"); len(sum.TextStale) != 1 {
		t.Fatalf("a text_sync answer makes affected nodes stale: %+v", sum)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "r", TextSync: true}); !errors.Is(err, ErrLedger) {
		t.Fatalf("text_sync only on findings and answers: %v", err)
	}
}

func TestEdgeProofRecordedPerDependent(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service"})
	mustCreate(t, idx, CreateInput{ID: "child", Name: "Child", Type: "service", DependsOn: []NodeID{"base"}, Verify: []string{"true"}})
	rep, err := CheckDependents(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "base"})
	if err != nil || len(rep.Dependents) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	rec, err := idx.RecordEdgeProof("base", "child", rep.Dependents[0].Report, "t")
	if err != nil || rec == nil || rec.Result != VerifyPassed {
		t.Fatalf("%+v %v", rec, err)
	}
	sum, _ := idx.LedgerSummaryFor("base")
	if len(sum.EdgeProofs) != 1 || sum.EdgeProofs[0].From != "child" {
		t.Fatalf("%+v", sum)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerEdgeProof, NodeID: "base", From: "ghost", To: "base", Command: "x", Result: VerifyPassed}); !errors.Is(err, ErrLedger) {
		t.Fatalf("edge nodes must exist: %v", err)
	}
}

func TestCheckDoneChangeNoteAllowsSharedManifest(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "api", Name: "API", Type: "service", Implementation: []string{"src/api/**"}})
	mustCreate(t, idx, CreateInput{ID: "deps", Name: "Deps", Type: "service", Implementation: []string{"go.mod"}, NodeExtras: NodeExtras{Shared: true}})
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, dir, "worktree", "add", "-b", "feat", wt)
	idx = reopen(t, dir)
	writeFile(t, filepath.Join(wt, "src", "api", "main.go"), "package api\n")
	writeFile(t, filepath.Join(wt, "go.mod"), "module x\n")

	rep, _ := CheckDone(idx, DoneOptions{Root: dir, FilesDir: wt, NodeID: "api"})
	if rep.Pass || !strings.Contains(strings.Join(rep.Problems, "\n"), "shared node deps") || !strings.Contains(strings.Join(rep.Problems, "\n"), "change note") {
		t.Fatalf("shared manifest edit needs a change note: %+v", rep.Problems)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeNote, Paths: []string{"go.mod"}, Reason: "new dependency for the api", Serves: []NodeID{"api"}, By: "agent"}); err != nil {
		t.Fatal(err)
	}
	rep, _ = CheckDone(idx, DoneOptions{Root: dir, FilesDir: wt, NodeID: "api"})
	if !rep.Pass || !strings.Contains(strings.Join(rep.Warnings, "\n"), "covered by change note") {
		t.Fatalf("a covering change note allows it and is reported: %+v", rep)
	}
	// An unrelated stray file is still a violation.
	writeFile(t, filepath.Join(wt, "stray.txt"), "x")
	rep, _ = CheckDone(idx, DoneOptions{Root: dir, FilesDir: wt, NodeID: "api"})
	if rep.Pass {
		t.Fatalf("%+v", rep)
	}
}
