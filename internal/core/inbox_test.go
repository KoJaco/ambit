package core

import "testing"

func inboxKeys(rows []InboxRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Kind + ":" + r.Key
	}
	return out
}

func TestInboxRowsAreOrderedAndFiltered(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service", Status: StatusNeedsReview})
	mustCreate(t, idx, CreateInput{ID: "app", Name: "App", Type: "service", DependsOn: []NodeID{"base"},
		NodeExtras: NodeExtras{HumanGates: []HumanGate{{Kind: GateCredential, Note: "api key"}}}})
	mustCreate(t, idx, CreateInput{ID: "solo", Name: "Solo", Type: "service"})

	minor, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "solo", Severity: SeverityMinor, Text: "naming"})
	blocker, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "solo", Severity: SeverityBlocker, Text: "race"})
	handed, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "solo", Severity: SeverityMajor, Text: "typo"})
	idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: handed.ID, Status: FindingOpen, Assignee: AssigneeAgent})
	asked, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerFinding, NodeID: "base", Severity: SeverityMajor, Text: "which queue?"})
	idx.AppendLedger(LedgerRecord{Kind: LedgerFindingStatus, Ref: asked.ID, Status: FindingNeedsOwner, Reason: "product call"})
	dec, _ := idx.AppendLedger(LedgerRecord{Kind: LedgerDecision, NodeID: "solo", Question: "Which cloud?", Affects: []NodeID{"base"}})
	pid, err := idx.Stage(StageInput{Source: OpRenameNode, Ops: []StageOp{{Op: OpRenameNode, NodeID: "solo", NewID: "single"}}})
	if err != nil {
		t.Fatal(err)
	}

	rows, err := idx.Inbox(InboxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// base holds up app (blocks 1): the decision naming it leads, then its owner question and
	// review; app's gate waits on nothing and follows. solo's rows hold up nothing.
	want := []string{"decision:" + dec.ID, "owner:" + asked.ID, "review:review:base", "finding:" + blocker.ID, "finding:" + handed.ID, "finding:" + minor.ID}
	got := inboxKeys(rows)
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Fatalf("order\n got %v\nwant prefix %v", got, want)
		}
	}
	last := rows[len(rows)-1]
	if last.Kind != InboxProposal || last.Key != pid || last.Proposal == nil || last.At == "" {
		t.Fatalf("a pending proposal is a row with its id and time: %+v", last)
	}
	var owner InboxRow
	for _, r := range rows {
		if r.Kind == InboxOwner {
			owner = r
		}
	}
	if owner.Reason != "product call" || owner.Assignee != AssigneeHuman || owner.NodeName != "Base" || owner.BlocksCount != 1 {
		t.Fatalf("%+v", owner)
	}
	var gate bool
	for _, r := range rows {
		gate = gate || (r.Kind == InboxGate && r.NodeID == "app" && r.Gate != nil && r.Gate.Kind == GateCredential)
	}
	if !gate {
		t.Fatalf("uncleared gate row missing: %v", got)
	}

	agent, _ := idx.Inbox(InboxOptions{Assignee: AssigneeAgent})
	if len(agent) != 1 || agent[0].Key != handed.ID || agent[0].Assignee != AssigneeAgent {
		t.Fatalf("only the finding handed to the agent: %v", inboxKeys(agent))
	}
	human, _ := idx.Inbox(InboxOptions{Assignee: AssigneeHuman})
	for _, r := range human {
		if r.Key == handed.ID {
			t.Fatal("an agent's finding is not in the human list")
		}
	}
	forBase, _ := idx.Inbox(InboxOptions{NodeID: "base"})
	for _, r := range forBase {
		if r.NodeID != "base" && !inboxNamesNode(r.NodeIDs, "base") {
			t.Fatalf("filter leaked %s", r.Key)
		}
	}
	if len(forBase) < 3 {
		t.Fatalf("decision, owner and review name base: %v", inboxKeys(forBase))
	}
	if _, err := idx.Inbox(InboxOptions{Assignee: "robot"}); err == nil {
		t.Fatal("unknown assignee")
	}
}

func TestInboxIsEmptyNotNull(t *testing.T) {
	idx, _ := planRepo(t)
	rows, err := idx.Inbox(InboxOptions{})
	if err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("%v %v", rows, err)
	}
}
