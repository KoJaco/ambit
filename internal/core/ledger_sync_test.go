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

func TestChangeNotesAreExactPathsForPlumbingOnly(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "api", Name: "API", Type: "service", Implementation: []string{"src/api/**"}})
	mustCreate(t, idx, CreateInput{ID: "web", Name: "Web", Type: "service", Implementation: []string{"src/web/**"}})
	mustCreate(t, idx, CreateInput{ID: "deps", Name: "Deps", Type: "service", Implementation: []string{"go.mod"}, NodeExtras: NodeExtras{Shared: true}})
	for _, bad := range [][]string{{"**"}, {"src/**"}, {"../x"}, {"/etc/passwd"}, {".arch/nodes/api.json"}, {"go.{mod,sum}"}} {
		if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeNote, Paths: bad, Reason: "r", Serves: []NodeID{"api"}}); !errors.Is(err, ErrLedger) {
			t.Errorf("paths %v must be rejected: %v", bad, err)
		}
	}
	n, err := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeNote, Paths: []string{"./go.mod", "src/web/main.go"}, Reason: "r", Serves: []NodeID{"api"}})
	if err != nil || n.Paths[0] != "go.mod" {
		t.Fatalf("paths are normalised: %+v %v", n, err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, dir, "worktree", "add", "-b", "feat", wt)
	idx = reopen(t, dir)
	writeFile(t, filepath.Join(wt, "go.mod"), "module x\n")
	writeFile(t, filepath.Join(wt, "src", "web", "main.go"), "package web\n")
	rep, _ := CheckDone(idx, DoneOptions{Root: dir, FilesDir: wt, NodeID: "api"})
	problems := strings.Join(rep.Problems, "\n")
	if strings.Contains(problems, "go.mod") {
		t.Fatalf("a shared manifest named in a note is allowed: %v", rep.Problems)
	}
	if !strings.Contains(problems, "src/web/main.go") {
		t.Fatalf("a note must not let a node edit another node's files: %v", rep.Problems)
	}
	// A note that serves another node does not apply.
	rep, _ = CheckDone(idx, DoneOptions{Root: dir, FilesDir: wt, NodeID: "web"})
	if !strings.Contains(strings.Join(rep.Problems, "\n"), "go.mod") {
		t.Fatalf("notes are per served node: %v", rep.Problems)
	}
}

func TestEdgeProofKeepsTheWorstResult(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service"})
	mustCreate(t, idx, CreateInput{ID: "child", Name: "Child", Type: "service", DependsOn: []NodeID{"base"}})
	rec, err := idx.RecordEdgeProof("base", "child", VerifyReport{NodeID: "child", Results: []VerifyResult{{Command: "a", Status: VerifyFailed}, {Command: "b", Status: VerifyNotRunnable}}}, "t")
	if err != nil || rec.Result != VerifyFailed {
		t.Fatalf("%+v %v", rec, err)
	}
}

func TestStrayFieldsAreDroppedOnWrite(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	r, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMinor, Text: "x", TextHashes: map[NodeID]string{"svc": "fake"}, From: "a", To: "b"})
	if err != nil || r.TextHashes != nil || r.From != "" || r.To != "" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestTextSyncClearsOnlyTheNodeWhoseTextChanged(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", Spec: "a-old"})
	mustCreate(t, idx, CreateInput{ID: "b", Name: "B", Type: "service", Spec: "b-old"})
	d, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, Question: "q", NodeID: "a", Affects: []NodeID{"b"}})
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerDecisionAnswer, Ref: d.ID, Answer: "x", By: "o", TextSync: true}); err != nil {
		t.Fatal(err)
	}
	stale, _ := idx.TextStaleAll()
	if len(stale["a"]) != 1 || len(stale["b"]) != 1 {
		t.Fatalf("%v", stale)
	}
	spec := "a-new"
	idx.Update("a", UpdateInput{Spec: &spec})
	stale, _ = idx.TextStaleAll()
	if len(stale["a"]) != 0 || len(stale["b"]) != 1 {
		t.Fatalf("editing a clears only a: %v", stale)
	}
}
