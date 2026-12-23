package core

import (
	"path/filepath"
	"strings"
	"testing"
)

// observeScope records and returns a scope observation of node in checkout wt (dir when "").
func observeScope(t *testing.T, idx *Index, dir, wt string, node NodeID, base string) LedgerRecord {
	t.Helper()
	rec, err := idx.Observe(ObserveOptions{Root: dir, FilesDir: wt, NodeID: node, Source: ObsScope, Base: base, By: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func observeSource(t *testing.T, idx *Index, dir, wt string, node NodeID, source string) LedgerRecord {
	t.Helper()
	rec, err := idx.Observe(ObserveOptions{Root: dir, FilesDir: wt, NodeID: node, Source: source, By: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func featureWorktree(t *testing.T, dir string) string {
	t.Helper()
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, dir, "worktree", "add", "-b", "feat", wt)
	return wt
}

func TestScopeObservationOnAFeatureBranch(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "api", Name: "API", Type: "service", Implementation: []string{"src/api/**"}})
	wt := featureWorktree(t, dir)
	idx = reopen(t, dir)

	if r := observeScope(t, idx, dir, wt, "api", ""); r.State != CheckNotConfigured {
		t.Fatalf("no changes: nothing was checked: %+v", r)
	}
	writeFile(t, filepath.Join(wt, "src", "api", "main.go"), "package api\n")
	if r := observeScope(t, idx, dir, wt, "api", ""); r.State != CheckPass {
		t.Fatalf("uncommitted in-scope work on a feature branch is checked: %+v", r)
	}
	writeFile(t, filepath.Join(wt, "elsewhere.txt"), "x")
	if r := observeScope(t, idx, dir, wt, "api", ""); r.State != CheckFail || !strings.Contains(r.Reason, "elsewhere.txt") {
		t.Fatalf("out of scope fails and names the file: %+v", r)
	}
}

func TestScopeObservationWithCommittedBranchWorkAndOtherNodesFiles(t *testing.T) {
	dir := commitTwoNodeRepo(t)
	idx := reopen(t, dir)
	wt := featureWorktree(t, dir)
	writeFile(t, filepath.Join(wt, "src", "payments", "pay.ts"), "x\n")
	gitCmd(t, wt, "add", "-A")
	gitCmd(t, wt, "commit", "-m", "pay")
	if r := observeScope(t, idx, dir, wt, "payments-service", ""); r.State != CheckPass {
		t.Fatalf("a clean branch: %+v", r)
	}
	writeFile(t, filepath.Join(wt, "src", "orders", "create.ts"), "changed\n")
	if r := observeScope(t, idx, dir, wt, "payments-service", ""); r.State != CheckFail || !strings.Contains(r.Reason, "src/orders/create.ts") {
		t.Fatalf("committed and uncommitted edits outside scope both count: %+v", r)
	}
}

func TestScopeObservationOnTrunkOrUnrelatedHistoryIsNotAPass(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "api", Name: "API", Type: "service", Implementation: []string{"src/api/**"}})
	writeFile(t, filepath.Join(dir, "src", "api", "main.go"), "package api\n")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "work")
	if r := observeScope(t, idx, dir, "", "api", ""); r.State == CheckPass {
		t.Fatalf("committed work on trunk was not examined: %+v", r)
	}
	gitCmd(t, dir, "checkout", "--orphan", "island")
	writeFile(t, filepath.Join(dir, "src", "api", "more.go"), "package api\n")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "island")
	if r := observeScope(t, idx, dir, "", "api", ""); r.State == CheckPass {
		t.Fatalf("no shared history with trunk must not read as a pass: %+v", r)
	}
}

func TestScopeObservationBaseAttributesIntegrationBranch(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", Implementation: []string{"src/a/**"}})
	mustCreate(t, idx, CreateInput{ID: "b", Name: "B", Type: "service", Implementation: []string{"src/b/**"}})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "model")
	gitCmd(t, dir, "checkout", "-b", "integration")
	writeFile(t, filepath.Join(dir, "src", "b", "other.go"), "package b\n")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "b work")
	base := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	writeFile(t, filepath.Join(dir, "src", "a", "mine.go"), "package a\n")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "a work")
	gitCmd(t, dir, "branch", "-f", "main", "HEAD~2")

	if r := observeScope(t, idx, dir, "", "a", ""); r.State != CheckFail || !strings.Contains(r.Reason, "src/b/other.go") {
		t.Fatalf("the automatic base sees b's work as a's: %+v", r)
	}
	if r := observeScope(t, idx, dir, "", "a", base); r.State != CheckPass {
		t.Fatalf("an explicit base attributes only a's work: %+v", r)
	}
}

func TestScopeObservationChangeNoteAllowsSharedManifest(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "api", Name: "API", Type: "service", Implementation: []string{"src/api/**"}})
	mustCreate(t, idx, CreateInput{ID: "deps", Name: "Deps", Type: "service", Implementation: []string{"go.mod"}, NodeExtras: NodeExtras{Shared: true}})
	wt := featureWorktree(t, dir)
	idx = reopen(t, dir)
	writeFile(t, filepath.Join(wt, "src", "api", "main.go"), "package api\n")
	writeFile(t, filepath.Join(wt, "go.mod"), "module x\n")

	r := observeScope(t, idx, dir, wt, "api", "")
	if r.State != CheckFail || !strings.Contains(r.Reason, "shared node deps") || !strings.Contains(r.Reason, "change note") {
		t.Fatalf("a shared manifest edit needs a change note: %+v", r)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeNote, Paths: []string{"go.mod"}, Reason: "new dependency for the api", Serves: []NodeID{"api"}, By: "agent"}); err != nil {
		t.Fatal(err)
	}
	r = observeScope(t, idx, dir, wt, "api", "")
	if r.State != CheckPass || !strings.Contains(r.Reason, "covered by change note") {
		t.Fatalf("a covering change note allows it and the observation says so: %+v", r)
	}
	writeFile(t, filepath.Join(wt, "stray.txt"), "x")
	if r = observeScope(t, idx, dir, wt, "api", ""); r.State != CheckFail {
		t.Fatalf("an unrelated stray file is still a violation: %+v", r)
	}
}

func TestDeliverableGlobIsNotAnUnmatchedDriftGlob(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "adr", Name: "ADR", Type: "service",
		Implementation: []string{"docs/decisions/0003-*.md", "src/adr/**"},
		NodeExtras:     NodeExtras{Deliverables: []string{"docs/decisions/0003-choice.md"}}})
	wt := featureWorktree(t, dir)
	idx = reopen(t, dir)

	// Nothing written yet: the glob that names the deliverable is not the problem; the missing
	// deliverable and the other empty glob are.
	d := observeSource(t, idx, dir, wt, "adr", ObsDrift)
	if d.State != CheckFail || !strings.Contains(d.Reason, "1 unmatched") {
		t.Fatalf("only src/adr/** is unmatched: %+v", d)
	}
	dv := observeSource(t, idx, dir, wt, "adr", ObsDeliverables)
	if dv.State != CheckFail || !strings.Contains(dv.Reason, "docs/decisions/0003-choice.md") {
		t.Fatalf("the missing deliverable is reported: %+v", dv)
	}
	writeFile(t, filepath.Join(wt, "docs", "decisions", "0003-choice.md"), "# 3\n")
	writeFile(t, filepath.Join(wt, "src", "adr", "x.go"), "package adr\n")
	if d = observeSource(t, idx, dir, wt, "adr", ObsDrift); d.State != CheckPass {
		t.Fatalf("after writing: %+v", d)
	}
	if dv = observeSource(t, idx, dir, wt, "adr", ObsDeliverables); dv.State != CheckPass {
		t.Fatalf("after writing: %+v", dv)
	}
}

func TestCompletionAdviceMilestonesRiskAndReview(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "part", Name: "Part", Type: "service", Implementation: []string{"src/part/**"},
		NodeExtras: NodeExtras{Milestones: []Milestone{{ID: "api", Status: "done"}, {ID: "ui", Status: "in_progress"}}}})
	mustCreate(t, idx, CreateInput{ID: "risky", Name: "Risky", Type: "service", Implementation: []string{"src/risky/**"}, Risk: "high"})
	mustCreate(t, idx, CreateInput{ID: "plain", Name: "Plain", Type: "service", Implementation: []string{"src/plain/**"}})
	advice := func(id NodeID) CompletionAdvice {
		idx.mu.Lock()
		defer idx.mu.Unlock()
		return completionAdviceFor(idx.activeMethodLocked(), idx.Nodes[id])
	}
	if c := advice("part"); c.FinishStatus != "needs_review" || !c.Partial || !strings.Contains(c.Reason, "ui") {
		t.Fatalf("partial: %+v", c)
	}
	if c := advice("risky"); c.FinishStatus != "needs_review" || c.Partial || !c.ReviewRequired {
		t.Fatalf("risky: %+v", c)
	}
	if c := advice("plain"); c.FinishStatus != "done" {
		t.Fatalf("plain: %+v", c)
	}
	all := []Milestone{{ID: "api", Status: "done"}, {ID: "ui", Status: "done"}}
	if err := idx.Update("part", UpdateInput{NodeExtrasPatch: NodeExtrasPatch{Milestones: &all}}); err != nil {
		t.Fatal(err)
	}
	if c := advice("part"); c.FinishStatus != "done" || c.Partial {
		t.Fatalf("all milestones done: %+v", c)
	}
}
