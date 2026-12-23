package core

import (
	"errors"
	"testing"
)

func TestAcceptedProposalWritesAmendmentsForItsCause(t *testing.T) {
	idx, _ := ledgerNode(t, nil)
	dec, err := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, NodeID: "svc", Question: "Use JWT?"})
	if err != nil {
		t.Fatal(err)
	}
	upd := func(spec string) []StageOp {
		return []StageOp{{Op: OpUpdateNode, NodeID: "svc", Update: UpdateInput{Spec: &spec}}}
	}
	if _, err := idx.Stage(StageInput{Source: OpUpdateNode, Ops: upd("a"), CausedBy: "nope"}); !errors.Is(err, ErrBadOperation) {
		t.Fatalf("an unknown cause is refused: %v", err)
	}
	amendments := func() int {
		all, _ := idx.ReadLedger("svc")
		n := 0
		for _, r := range all {
			if r.Kind == LedgerAmendment && r.Ref == dec.ID {
				n++
			}
		}
		return n
	}
	plain, err := idx.Stage(StageInput{Source: OpUpdateNode, Ops: upd("no cause")})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := idx.AcceptAll(plain); err != nil || len(res.Applied) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if amendments() != 0 {
		t.Fatal("no cause, no amendment")
	}
	id, err := idx.Stage(StageInput{Source: OpUpdateNode, Ops: upd("use JWT"), CausedBy: dec.ID})
	if err != nil {
		t.Fatal(err)
	}
	if sums, _ := idx.ListProposals(); len(sums) != 1 || sums[0].CausedBy != dec.ID {
		t.Fatalf("the summary shows the cause: %+v", sums)
	}
	if amendments() != 0 {
		t.Fatal("nothing is written until accepted")
	}
	if res, err := idx.AcceptAll(id); err != nil || len(res.Applied) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if amendments() != 1 {
		t.Fatalf("want one amendment, got %d", amendments())
	}
}
