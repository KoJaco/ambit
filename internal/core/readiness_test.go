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

func TestMilestoneScopeIsValidatedAndCopied(t *testing.T) {
	idx, _ := planRepo(t)
	bad := [][]string{{"/abs/**"}, {"../x"}, {"src/[**"}, {""}}
	for _, g := range bad {
		in := CreateInput{ID: NodeID("n" + strings.Repeat("x", len(g[0]))), Name: "N", Type: "service",
			NodeExtras: NodeExtras{Milestones: []Milestone{{ID: "m", Scope: g}}}}
		if _, err := idx.Create(in); err == nil {
			t.Errorf("scope %q must be rejected", g)
		}
	}
	id := mustCreate(t, idx, CreateInput{ID: "n", Name: "N", Type: "service", Scope: []string{"src/**"},
		NodeExtras: NodeExtras{Milestones: []Milestone{{ID: "api", Scope: []string{"src/api/**", "src/api/**", " src/lib/** "}}}}})
	idx.mu.Lock()
	got := idx.Nodes[id].Milestones[0].Scope
	idx.mu.Unlock()
	if strings.Join(got, ",") != "src/api/**,src/lib/**" {
		t.Fatalf("deduplicated and trimmed: %v", got)
	}
	reloaded := reopen(t, idx.Dir)
	if g := reloaded.Nodes["n"].Milestones[0].Scope; len(g) != 2 {
		t.Fatalf("milestone scope survives a reload: %v", g)
	}
}

func TestLintMilestoneScopeOutsideNode(t *testing.T) {
	idx, _ := lintIdx(t, "advisory", RuleMilestoneScope)
	mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", Scope: []string{"src/a/**"},
		NodeExtras: NodeExtras{Milestones: []Milestone{{ID: "in", Scope: []string{"src/a/ui/**"}}, {ID: "out", Scope: []string{"src/b/**"}}}}})
	f := onlyRule(findingsFor(t, idx, CheckModelOptions{}), RuleMilestoneScope)
	if len(f) != 1 || !strings.Contains(f[0].Message, "milestone out") {
		t.Fatalf("%+v", f)
	}
}

func TestReadinessMilestonesUseTheirOwnGlobsAndTrailers(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"},
		NodeExtras: NodeExtras{Milestones: []Milestone{{ID: "api", Scope: []string{"svc/api/**"}}, {ID: "ui", Scope: []string{"svc/ui/**"}}}}})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")
	apiCommit := commitFile(t, dir, "svc/api/a.go", "a", "api work\n\nAmbit-Node: svc\nAmbit-Milestone: api")
	commitFile(t, dir, "svc/ui/u.go", "u", "ui work\n\nAmbit-Node: svc\nAmbit-Milestone: ui")

	for _, ms := range []string{"api", "ui"} {
		if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, Source: ObsVerify, State: CheckPass, NodeID: "svc", Command: "true", Milestone: ms, Commit: apiCommit}); err != nil {
			t.Fatal(err)
		}
	}
	rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if err != nil || len(rd.Milestones) != 2 {
		t.Fatalf("%+v %v", rd.Milestones, err)
	}
	byID := map[string]ReadinessMilestone{}
	for _, m := range rd.Milestones {
		byID[m.ID] = m
	}
	if got := byID["api"].Commits; len(got) != 1 || got[0] != apiCommit {
		t.Fatalf("the api milestone owns only its trailer commit: %v", got)
	}
	// Both observations were taken at the api commit. The ui commit came after: it is inside
	// the ui milestone's globs only.
	if l := lineOf(Readiness{Lines: byID["api"].Lines}, LineVerify, "true"); l == nil || l.Staleness.Stale {
		t.Fatalf("a later change under svc/ui does not make the api milestone's evidence stale: %+v", l)
	}
	if l := lineOf(Readiness{Lines: byID["ui"].Lines}, LineVerify, "true"); l == nil || !l.Staleness.Stale || !strings.Contains(l.Staleness.Reason, "svc/ui/u.go") {
		t.Fatalf("the ui milestone's evidence is stale: %+v", l)
	}
}

func TestReadinessLinesAreAgedAgainstTheFilesTheyLookAt(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) {
		in.Scope = []string{"svc/**"}
		in.Implementation = []string{"impl/**"}
		in.NodeExtras = NodeExtras{Deliverables: []string{"docs/out.md"}}
	})
	head := commitFile(t, dir, "svc/a.go", "a", "a")
	for _, src := range []string{ObsScope, ObsDeliverables, ObsDrift} {
		if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, Source: src, State: CheckPass, NodeID: "svc", Commit: head}); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, dir, "other/x.go", "x", "outside scope")
	commitFile(t, dir, "docs/out.md", "x", "deliverable")
	commitFile(t, dir, "impl/y.go", "y", "implementation")
	rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{LineScope, LineDeliverables, LineDrift} {
		if l := lineOf(rd, k, ""); l == nil || !l.Staleness.Stale {
			t.Fatalf("%s line is stale after a change it looks at: %+v", k, l)
		}
	}
	// A change outside scope matters to the scope observation only.
	idx2, dir2 := ledgerNode(t, func(in *CreateInput) { in.Scope = []string{"svc/**"} })
	h2 := commitFile(t, dir2, "svc/a.go", "a", "a")
	idx2.AppendLedger(LedgerRecord{Kind: LedgerObservation, Source: ObsDrift, State: CheckPass, NodeID: "svc", Commit: h2})
	idx2.AppendLedger(LedgerRecord{Kind: LedgerObservation, Source: ObsScope, State: CheckPass, NodeID: "svc", Commit: h2})
	commitFile(t, dir2, "other/x.go", "x", "outside scope")
	rd2, _ := idx2.Readiness(ReadinessOptions{Root: dir2, NodeID: "svc"})
	if l := lineOf(rd2, LineScope, ""); !l.Staleness.Stale {
		t.Fatalf("an edit outside scope is what the scope check is about: %+v", l)
	}
	if l := lineOf(rd2, LineDrift, ""); l.Staleness.Stale {
		t.Fatalf("drift on scope globs is not affected by other/: %+v", l)
	}
}

func TestReadinessReAcknowledgeAfterTheScopeChangesAgain(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Scope = []string{"svc/**"}; in.Verify = []string{"true"} })
	commitFile(t, dir, "svc/a.go", "a", "a")
	rep, _ := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	recs, _ := idx.RecordVerifyRun(rep, "t")
	commitFile(t, dir, "svc/b.go", "b", "b")
	idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: recs[0].ID, Reason: "first"})
	commitFile(t, dir, "svc/c.go", "c", "c")
	rd, _ := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	l := lineOf(rd, LineVerify, "true")
	if !l.Staleness.Stale || l.Acknowledged == nil || l.Acknowledged.Reason != "first" {
		t.Fatalf("stale again, with the earlier acknowledgement still shown: %+v", l)
	}
	idx.AppendLedger(LedgerRecord{Kind: LedgerAcknowledge, Ref: recs[0].ID, Reason: "second"})
	rd, _ = idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if l = lineOf(rd, LineVerify, "true"); l.Staleness.Stale || l.Acknowledged.Reason != "second" {
		t.Fatalf("a second acknowledgement covers it: %+v", l)
	}
}

func TestReadinessMilestoneReviewAndClaimLines(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) {
		in.Scope = []string{"svc/**"}
		in.NodeExtras = NodeExtras{Milestones: []Milestone{{ID: "api"}}}
	})
	commitFile(t, dir, "svc/a.go", "a", "a")
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictBlocker, By: "r", Milestone: "api", Text: "no"}); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerClaim, NodeID: "svc", Text: "api done", Milestone: "api"}); err != nil {
		t.Fatal(err)
	}
	rd, _ := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	ms := rd.Milestones[0]
	r := lineOf(Readiness{Lines: ms.Lines}, LineReview, "")
	c := lineOf(Readiness{Lines: ms.Lines}, LineClaim, "")
	if r == nil || r.State != CheckFail || c == nil || c.State != CheckNotConfigured {
		t.Fatalf("a blocking review fails and a claim naming no paths examined nothing: %+v %+v", r, c)
	}
	if !strings.Contains(strings.Join(ms.Unmet, "\n"), "review") {
		t.Fatalf("milestone lines reach the milestone's unmet: %v", ms.Unmet)
	}
}

func TestClaimPathsAreCleaned(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	for _, bad := range []string{"../../etc/passwd", "/etc/passwd", "src/**"} {
		if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerClaim, NodeID: "svc", Text: "x", Paths: []string{bad}}); !errors.Is(err, ErrLedger) {
			t.Errorf("claim path %q must be rejected: %v", bad, err)
		}
	}
	rec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerClaim, NodeID: "svc", Text: "x", Paths: []string{"./docs/a.md"}})
	if err != nil || rec.Paths[0] != "docs/a.md" {
		t.Fatalf("%+v %v", rec, err)
	}
	rd, _ := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if l := lineOf(rd, LineClaim, ""); l == nil || l.State != CheckFail || !strings.Contains(l.Reason, "docs/a.md") {
		t.Fatalf("a claimed path that does not exist fails: %+v", l)
	}
}
