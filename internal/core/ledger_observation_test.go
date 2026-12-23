package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestObservationValidationAndLegacyMapping(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"} })
	bad := []LedgerRecord{
		{Kind: LedgerObservation, NodeID: "svc", Source: "nope", State: CheckPass},
		{Kind: LedgerObservation, NodeID: "svc", Source: ObsVerify, State: "green", Command: "x"},
		{Kind: LedgerObservation, NodeID: "svc", Source: ObsVerify, State: ObsNotRunnable, Command: "x"},
		{Kind: LedgerObservation, NodeID: "svc", Source: ObsVerify, State: CheckPass},
		{Kind: LedgerObservation, Source: ObsScope, State: CheckPass},
	}
	for i, r := range bad {
		if _, err := idx.AppendLedger(r); !errors.Is(err, ErrLedger) {
			t.Fatalf("case %d should be rejected: %v", i, err)
		}
	}
	// not_configured needs no command; a timeout is a fail with a reason.
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsDeliverables, State: CheckNotConfigured, Reason: "no deliverables"}); err != nil {
		t.Fatal(err)
	}
	rec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsVerify, State: CheckFail, Reason: "timeout", Command: "true"})
	if err != nil || rec.Result != VerifyTimeout {
		t.Fatalf("%+v %v", rec, err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsVerify, State: CheckPass, Command: "true"}); err != nil {
		t.Fatal(err)
	}
	sum, _ := idx.LedgerSummaryFor("svc")
	if sum.VerifyState != CheckPass || len(sum.LatestVerify) != 1 {
		t.Fatalf("an observation of a verify run feeds the verify state: %+v", sum)
	}
}

func TestCommitsMustResolveAndObservationsRecordDirty(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Verify = []string{"true"} })
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "r", Commit: "deadbeef"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("a commit that does not exist is rejected: %v", err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "r", Commit: "--all"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("an option is not a commit: %v", err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "r", CommitRange: &CommitRange{Base: "HEAD", Head: "nope"}}); !errors.Is(err, ErrLedger) {
		t.Fatalf("range ends are checked: %v", err)
	}
	head := gitCmd(t, dir, "rev-parse", "HEAD")
	rec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReview, NodeID: "svc", Verdict: VerdictApprove, By: "r", Commit: head[:10]})
	if err != nil || rec.Commit != strings.TrimSpace(head) {
		t.Fatalf("a short sha is stored in full: %+v %v", rec, err)
	}

	rep, _ := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	rep.Dir = dir
	recs, err := idx.RecordVerifyRun(rep, "t")
	if err != nil || recs[0].Dirty || recs[0].Commit != strings.TrimSpace(head) {
		t.Fatalf("clean tree: %+v %v", recs, err)
	}
	writeFile(t, filepath.Join(dir, "README.md"), "changed\n")
	rep, _ = RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	rep.Dir = dir
	recs, err = idx.RecordVerifyRun(rep, "t")
	if err != nil || !recs[0].Dirty || recs[0].DiffHash == "" {
		t.Fatalf("dirty tree is recorded, not refused: %+v %v", recs, err)
	}
}

func TestNewKindsAreValidated(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	f, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMajor, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	bad := []LedgerRecord{
		{Kind: LedgerClaim, NodeID: "svc"},
		{Kind: LedgerMerge, NodeID: "svc"},
		{Kind: LedgerMerge, NodeID: "svc", Commit: head, ObservationIDs: []string{"nope"}},
		{Kind: LedgerAmendment, NodeID: "svc", Text: "t", Ref: "nope"},
		{Kind: LedgerAmendment, NodeID: "svc", Text: "t"},
		{Kind: LedgerAcknowledge, Ref: f.ID},
		{Kind: LedgerAcknowledge, Ref: "nope", Reason: "typo"},
	}
	for i, r := range bad {
		if _, err := idx.AppendLedger(r); !errors.Is(err, ErrLedger) {
			t.Fatalf("case %d should be rejected: %v", i, err)
		}
	}
	obs, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsRepo, State: CheckPass, Command: "go test ./...", Commit: head})
	other, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsScope, State: CheckPass})
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerMerge, NodeID: "svc", Commit: head, ObservationIDs: []string{other.ID}}); !errors.Is(err, ErrLedger) {
		t.Fatalf("a merge links only repo observations taken at its commit: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	good := []LedgerRecord{
		{Kind: LedgerClaim, NodeID: "svc", Text: "deliverable exists", Paths: []string{"a.md"}, By: "agent"},
		{Kind: LedgerMerge, NodeID: "svc", Commit: head, ObservationIDs: []string{obs.ID}, Branch: "stage/x"},
		{Kind: LedgerAmendment, NodeID: "svc", Text: "contract fixed", Ref: f.ID},
		{Kind: LedgerAcknowledge, Ref: f.ID, Reason: "typo fix", By: "h"},
	}
	for i, r := range good {
		rec, err := idx.AppendLedger(r)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if r.Kind == LedgerAcknowledge && rec.NodeID != "svc" {
			t.Fatalf("an acknowledgement takes its record's node: %+v", rec)
		}
	}
}

func TestSchema1RecordsStillRead(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	writeFile(t, filepath.Join(dir, ".arch", "ledger", "svc", "20260101T000000.000001Z-verify_run-aaaaaaaa.json"),
		`{"schema":1,"id":"20260101T000000.000001Z-verify_run-aaaaaaaa","kind":"verify_run","node_id":"svc","at":"2026-01-01T00:00:00.000001Z","command":"true","result":"passed"}`)
	recs, err := idx.ReadLedger("svc")
	if err != nil || len(recs) != 1 || recs[0].Result != VerifyPassed {
		t.Fatalf("%+v %v", recs, err)
	}
}

func TestRenameKeepsRecordsOnTheNode(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	f, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "old finding"})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := idx.Stage(StageInput{Source: OpRenameNode, Ops: []StageOp{{Op: OpRenameNode, NodeID: "svc", NewID: "service"}}})
	if err != nil {
		t.Fatal(err)
	}
	acceptAllOK(t, idx, pid)
	idx = reopen(t, dir)
	sum, err := idx.LedgerSummaryFor("service")
	if err != nil || len(sum.OpenFindings) != 1 || sum.OpenFindings[0].NodeID != "service" {
		t.Fatalf("the finding follows the node: %+v %v", sum, err)
	}
	if blockers, _ := idx.DoneBlockersFor("service"); len(blockers) == 0 {
		t.Fatal("the open blocker still gates the renamed node")
	}
	// Closing it by id still works, and a later record lands under the new id.
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: f.ID, Status: FindingResolved}); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "service", Severity: SeverityMinor, Text: "new"}); err != nil {
		t.Fatal(err)
	}
	// A node later created under the old id does not inherit records written before the rename.
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc again", Type: "service"})
	again, _ := idx.LedgerSummaryFor("svc")
	if len(again.OpenFindings) != 0 {
		t.Fatalf("a recreated id must not capture the renamed node's records: %+v", again)
	}
	recs, _ := idx.ReadLedger("service")
	if len(recs) < 3 {
		t.Fatalf("records of the renamed node: %d", len(recs))
	}
}

func TestLedgerCacheSeesNewRecords(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	for i := 0; i < 3; i++ {
		if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMinor, Text: "n"}); err != nil {
			t.Fatal(err)
		}
		recs, _ := idx.ReadLedger("svc")
		if len(recs) != i+1 {
			t.Fatalf("after append %d read %d", i+1, len(recs))
		}
	}
}

func TestRolledBackRenameLeavesNoAlias(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	mustCreate(t, idx, CreateInput{ID: "other", Name: "Other", Type: "service"})
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityBlocker, Text: "still open"}); err != nil {
		t.Fatal(err)
	}
	pid, err := idx.Stage(StageInput{Source: OpRenameNode, Ops: []StageOp{
		{Op: OpRenameNode, NodeID: "svc", NewID: "service"},
		{Op: OpRenameNode, NodeID: "other", NewID: "other-two"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The first rename completes (and writes its alias); the second fails, so the accept rolls back.
	layouts := 0
	applyHook = func(step string) error {
		if step == "layouts" {
			layouts++
			if layouts == 2 {
				return errors.New("boom")
			}
		}
		return nil
	}
	defer func() { applyHook = nil }()
	res, err := idx.AcceptAll(pid)
	if err != nil || len(res.Failed) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	applyHook = nil
	if !idx.HasNode("svc") || idx.HasNode("service") {
		t.Fatal("the model rolled back")
	}
	if names := idx.renameRecordFiles(); len(names) != 0 {
		t.Fatalf("a rolled-back rename leaves no alias: %v", names)
	}
	if blockers, _ := idx.DoneBlockersFor("svc"); len(blockers) == 0 {
		t.Fatal("the open blocker still gates svc")
	}
	_ = dir
}

func TestRecordWrittenUnderOldIdAfterRenameStillFollows(t *testing.T) {
	idx, dir := ledgerNode(t, nil)
	pid, err := idx.Stage(StageInput{Source: OpRenameNode, Ops: []StageOp{{Op: OpRenameNode, NodeID: "svc", NewID: "service"}}})
	if err != nil {
		t.Fatal(err)
	}
	acceptAllOK(t, idx, pid)
	// A checkout that had not seen the rename files a blocker under the old id, after it.
	writeFile(t, filepath.Join(dir, ".arch", "ledger", "svc", "99990101T000000.000001Z-finding-late0001.json"),
		`{"schema":2,"id":"99990101T000000.000001Z-finding-late0001","kind":"finding","node_id":"svc","at":"9999-01-01T00:00:00.000001Z","severity":"blocker","text":"late"}`)
	sum, err := idx.LedgerSummaryFor("service")
	if err != nil || len(sum.OpenFindings) != 1 {
		t.Fatalf("a late record under the old id follows the rename: %+v %v", sum, err)
	}
}

func TestVerifyIsStampedBeforeTheRunAndSaysWhenTheCheckoutChanged(t *testing.T) {
	idx, dir := planRepo(t)
	started := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service",
		Verify:     []string{"git -c user.email=a@b -c user.name=n commit --allow-empty -qm landed-meanwhile"},
		NodeExtras: NodeExtras{Requires: &Requires{Tools: []string{"git"}}}})
	// Commit the model so the stamp is clean when the run starts.
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	started = strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	rep, err := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if err != nil || rep.State != CheckPass {
		t.Fatalf("%+v %v", rep, err)
	}
	if !rep.ChangedDuringRun || rep.Commit != started {
		t.Fatalf("the run is stamped with the code it started on, and flags the change: %+v", rep)
	}
	recs, err := idx.RecordVerifyRun(rep, "t")
	if err != nil || recs[0].Commit != started || !recs[0].Dirty || !strings.Contains(recs[0].Reason, "changed while") {
		t.Fatalf("the record is about the starting commit and says it moved: %+v %v", recs, err)
	}
}

func TestDirtyHashCoversUntrackedContentAndGitErrorsAreNotClean(t *testing.T) {
	_, dir := planRepo(t)
	if dirty, _ := worktreeState(t.TempDir()); dirty {
		t.Fatal("a directory that is not a git work tree has no dirty state")
	}
	writeFile(t, filepath.Join(dir, "new.txt"), "one")
	d1, h1 := worktreeState(dir)
	writeFile(t, filepath.Join(dir, "new.txt"), "two")
	d2, h2 := worktreeState(dir)
	if !d1 || !d2 || h1 == "" || h1 == h2 {
		t.Fatalf("editing an untracked file changes the hash: %v %q / %v %q", d1, h1, d2, h2)
	}
	// A repository with no commit yet: staged files are not committed.
	fresh := t.TempDir()
	gitInitRepo(t, fresh)
	writeFile(t, filepath.Join(fresh, "a.txt"), "a")
	gitCmd(t, fresh, "add", "a.txt")
	if dirty, _ := worktreeState(fresh); !dirty {
		t.Fatal("staged files in a repository with no commit are dirty")
	}
}
