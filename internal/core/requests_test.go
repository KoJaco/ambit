package core

import (
	"errors"
	"strings"
	"testing"
)

func requestPair(t *testing.T) *Index {
	t.Helper()
	idx, dir := ledgerNode(t, nil)
	mustCreate(t, idx, CreateInput{ID: "api", Name: "Api", Type: "service"})
	reqDir = dir
	return idx
}

var reqDir string

func TestChangeRequestValidationAndLifecycle(t *testing.T) {
	idx := requestPair(t)
	for i, r := range []LedgerRecord{
		{Kind: LedgerChangeRequest, From: "svc", To: "svc", Text: "x"},
		{Kind: LedgerChangeRequest, From: "svc", To: "ghost", Text: "x"},
		{Kind: LedgerChangeRequest, From: "svc", To: "api"},
		{Kind: LedgerRequestStatus, Ref: "nope", Status: RequestAccepted},
	} {
		if _, err := idx.AppendLedger(r); !errors.Is(err, ErrLedger) {
			t.Fatalf("case %d should be refused: %v", i, err)
		}
	}
	req, err := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeRequest, From: "svc", To: "api", Text: "export Sign", Paths: []string{"api/sign.go"}, BlocksSource: true})
	if err != nil {
		t.Fatal(err)
	}
	if req.NodeID != "api" {
		t.Fatalf("a request is filed under its target: %+v", req)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: RequestDeclined}); !errors.Is(err, ErrLedger) {
		t.Fatalf("declining needs a reason: %v", err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: "open"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("a bad status is refused: %v", err)
	}
	in, out, err := idx.RequestsFor("api")
	if err != nil || len(in) != 1 || in[0].Status != RequestOpen || len(out) != 0 {
		t.Fatalf("%+v %+v %v", in, out, err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: RequestAccepted}); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: RequestAccepted}); !errors.Is(err, ErrLedger) {
		t.Fatalf("accepting twice: %v", err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: RequestDone}); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: RequestDeclined, Reason: "late"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("a done request is final: %v", err)
	}
	all, _ := idx.Requests()
	if len(all) != 1 || all[0].Status != RequestDone {
		t.Fatalf("%+v", all)
	}
}

func TestChangeRequestSurfaces(t *testing.T) {
	idx := requestPair(t)
	req, err := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeRequest, From: "svc", To: "api", Text: "export Sign", BlocksSource: true})
	if err != nil {
		t.Fatal(err)
	}
	brief, _ := idx.Brief("api")
	if !strings.Contains(brief, "Requests from other nodes") || !strings.Contains(brief, "export Sign") {
		t.Fatalf("target brief:\n%s", brief)
	}
	brief, _ = idx.Brief("svc")
	if !strings.Contains(brief, "you are waiting on this") {
		t.Fatalf("filer brief:\n%s", brief)
	}
	plan, _ := BuildOrder(idx, "")
	for _, it := range plan.Order {
		if it.ID == "api" && (it.RequestsOpen != 1 || len(it.RequestedBy) != 1 || it.RequestedBy[0] != "svc") {
			t.Fatalf("%+v", it)
		}
		if it.ID == "svc" && it.RequestsOpen != 0 {
			t.Fatalf("a request does not mark its filer: %+v", it)
		}
	}
	rows, _ := idx.Inbox(InboxOptions{})
	found := false
	for _, r := range rows {
		if r.Kind == InboxRequest && r.Key == req.ID && r.Request != nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("no inbox row: %+v", rows)
	}
	// Accepted requests leave the inbox (nobody needs to decide) but stay open on the target.
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: req.ID, Status: RequestAccepted}); err != nil {
		t.Fatal(err)
	}
	rows, _ = idx.Inbox(InboxOptions{})
	for _, r := range rows {
		if r.Kind == InboxRequest {
			t.Fatalf("an accepted request is not waiting for a decision: %+v", r)
		}
	}
}

func TestBlockingRequestShowsAnUnmetLineUntilDoneOrDeclined(t *testing.T) {
	idx := requestPair(t)
	dir := reqDir
	lineFor := func() *ReadinessLine {
		rd, err := idx.Readiness(ReadinessOptions{Root: dir, NodeID: "svc"})
		if err != nil {
			t.Fatal(err)
		}
		for i := range rd.Lines {
			if rd.Lines[i].Kind == LineRequest {
				return &rd.Lines[i]
			}
		}
		return nil
	}
	advisory, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeRequest, From: "svc", To: "api", Text: "nice to have"})
	if lineFor() != nil {
		t.Fatal("an advisory request is not a readiness line")
	}
	blocking, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerChangeRequest, From: "svc", To: "api", Text: "need Sign", BlocksSource: true})
	if l := lineFor(); l == nil || l.State != CheckFail || !strings.Contains(l.Reason, "need Sign") {
		t.Fatalf("%+v", l)
	}
	_, _ = idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: advisory.ID, Status: RequestDone})
	if l := lineFor(); l == nil || l.State != CheckFail {
		t.Fatal("finishing the advisory one changes nothing")
	}
	if _, err := idx.AppendLedger(LedgerRecord{Kind: LedgerRequestStatus, Ref: blocking.ID, Status: RequestDeclined, Reason: "not needed"}); err != nil {
		t.Fatal(err)
	}
	if l := lineFor(); l == nil || l.State != CheckPass {
		t.Fatalf("declined clears the wait: %+v", l)
	}
}
