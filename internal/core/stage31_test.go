package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportAndPromotionValidation(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Deliverables = []string{"docs/spike.md"} })
	bad := []LedgerRecord{
		{Kind: LedgerReport, NodeID: "svc", Text: "body"},
		{Kind: LedgerReport, NodeID: "svc", Title: "t"},
		{Kind: LedgerReport, Title: "t", Text: "body"},
		{Kind: LedgerReport, NodeID: "svc", Title: "t", Text: strings.Repeat("x", MaxReportBytes+1)},
		{Kind: LedgerPromotion, Ref: "nope", Paths: []string{"docs/spike.md"}},
		{Kind: LedgerObservation, NodeID: "svc", Source: ObsScope, State: CheckPass, Origin: "root"},
	}
	for i, r := range bad {
		if _, err := idx.AppendLedger(r); !errors.Is(err, ErrLedger) {
			t.Fatalf("case %d should be rejected: %v", i, err)
		}
	}
	rep, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReport, NodeID: "svc", Title: "Spike", Text: "# Findings\n", Origin: OriginAgent, Actor: "agent-a", Role: "implementer"})
	if err != nil || rep.Title != "Spike" || rep.Origin != "" {
		t.Fatalf("origin is kept only on observations: %+v %v", rep, err)
	}
}

func TestPromoteReportWritesInsideDeliverablesOnly(t *testing.T) {
	idx, dir := ledgerNode(t, func(in *CreateInput) { in.Deliverables = []string{"docs/spike.md", "out"} })
	rep, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReport, NodeID: "svc", Title: "Spike", Text: "# Findings"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"README.md", "../x.md", "/etc/x", ".arch/x.md", "docs/*.md", "docs/other.md"} {
		if _, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: p}); !errors.Is(err, ErrLedger) {
			t.Fatalf("%q should be refused: %v", p, err)
		}
	}
	pr, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "docs/spike.md", By: "architect", Actor: "architect", Role: "architect"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "docs", "spike.md"))
	if string(got) != "# Findings\n" || pr.Ref != rep.ID || !strings.HasPrefix(pr.Artifact, "sha256:") || pr.NodeID != "svc" {
		t.Fatalf("%q %+v", got, pr)
	}
	// Promoting the same thing again is a no-op that returns the first record.
	again, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "docs/spike.md"})
	if err != nil || again.ID != pr.ID {
		t.Fatalf("idempotent: %+v %v", again, err)
	}
	// A different file already there is not clobbered without overwrite.
	writeFile(t, filepath.Join(dir, "out", "a.md"), "mine\n")
	if _, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "out/a.md"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("clobber: %v", err)
	}
	if _, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "out/a.md", Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	// Under a deliverable directory is fine; a symbolic link out of the repo is not.
	if _, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "out/sub/b.md"}); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "out", "link")); err == nil {
		if _, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "out/link/c.md"}); !errors.Is(err, ErrLedger) {
			t.Fatalf("symlink escape: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outside, "c.md")); err == nil {
			t.Fatal("wrote outside the repo")
		}
	}
	notAReport, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "svc", Severity: SeverityMinor, Text: "x"})
	if _, err := idx.PromoteReport(PromoteOptions{ReportID: notAReport.ID, Path: "docs/spike.md"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("only reports: %v", err)
	}
}

func TestSelfReportedPassNeedsAnAmbitOrCIRecordForArchitectDone(t *testing.T) {
	idx, dir := doneRepo(t)
	if err := idx.SetDonePolicy(DonePolicy{ArchitectMayMarkDone: true}); err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsScope, State: CheckPass, Command: "scope", Commit: head, Origin: OriginAgent, Actor: "implementer-1"}); err != nil {
		t.Fatal(err)
	}
	review(t, idx, "reviewer-2")
	arch := StatusCaller{Role: "architect", Actor: "architect"}
	err := idx.UpdateStatusAs("svc", StatusDone, arch)
	if !errors.Is(err, ErrCompletionGate) || !strings.Contains(err.Error(), "only an agent's own report") {
		t.Fatalf("self-reported scope: %v", err)
	}
	rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, l := range rd.Lines {
		if l.Kind == LineScope && l.SelfReported && !l.Corroborated && l.Origin == OriginAgent {
			found = true
		}
	}
	if !found {
		t.Fatalf("readiness should label the line: %+v", rd.Lines)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerObservation, NodeID: "svc", Source: ObsScope, State: CheckPass, Command: "scope", Commit: head, Origin: OriginAmbit}); err != nil {
		t.Fatal(err)
	}
	if err := idx.UpdateStatusAs("svc", StatusDone, arch); err != nil {
		t.Fatalf("an ambit-run pass at the same commit corroborates: %v", err)
	}
}

func TestInboxListsUnpromotedReportsOnly(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Deliverables = []string{"docs/spike.md"} })
	rep, err := idx.AppendLedger(LedgerRecord{Kind: LedgerReport, NodeID: "svc", Title: "Spike", Text: "body", Actor: "agent-a"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := idx.Inbox(InboxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got *InboxRow
	for i := range rows {
		if rows[i].Kind == InboxReport {
			got = &rows[i]
		}
	}
	if got == nil || got.Key != rep.ID || got.Report == nil || got.Report.By != "agent-a" || len(got.Report.Deliverables) != 1 || got.Assignee != AssigneeHuman {
		t.Fatalf("%+v", rows)
	}
	if _, err := idx.PromoteReport(PromoteOptions{ReportID: rep.ID, Path: "docs/spike.md"}); err != nil {
		t.Fatal(err)
	}
	rows, _ = idx.Inbox(InboxOptions{})
	for _, r := range rows {
		if r.Kind == InboxReport {
			t.Fatalf("a promoted report is no longer waiting: %+v", r)
		}
	}
}
