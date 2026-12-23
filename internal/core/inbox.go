package core

import (
	"fmt"
	"sort"
	"strings"
)

// Inbox row kinds, in the order they are listed when they hold up the same number of nodes.
const (
	InboxDecision = "decision"
	InboxOwner    = "owner"
	InboxFinding  = "finding"
	InboxSync     = "sync"
	InboxReview   = "review"
	InboxGate     = "gate"
	InboxProposal = "proposal"
	InboxReport   = "report"
	InboxRequest  = "request"
)

// Who an inbox row waits on.
const (
	AssigneeHuman = "human"
	// AssigneeAgent (ledger.go) marks findings handed to an agent.
)

var inboxKindRank = map[string]int{InboxDecision: 0, InboxOwner: 1, InboxFinding: 2, InboxSync: 3, InboxReview: 4, InboxGate: 5, InboxProposal: 6, InboxReport: 7, InboxRequest: 8}
var inboxSeverityRank = map[string]int{SeverityBlocker: 0, SeverityMajor: 1, SeverityMinor: 2}

// InboxRow is one thing waiting on someone. Common fields say what, where, who and how much it
// holds up; the payload fields are set by kind.
type InboxRow struct {
	Kind     string `json:"kind"`
	Key      string `json:"key"`
	NodeID   NodeID `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	// Assignee is "human" or "agent" (a finding handed to an agent).
	Assignee string `json:"assignee"`
	// BlocksCount is how many unfinished nodes wait on this row's node (the most, for a decision
	// naming several).
	BlocksCount int    `json:"blocks_count"`
	At          string `json:"at,omitempty"`
	Severity    string `json:"severity,omitempty"`
	// Text is a one-line description, enough to act on without the payload.
	Text string `json:"text"`
	// Reason is what an agent said when it sent a finding to the owner (kind owner).
	Reason string `json:"reason,omitempty"`

	Finding   *LedgerFindingView  `json:"finding,omitempty"`
	Decision  *LedgerDecisionView `json:"decision,omitempty"`
	Blockers  []string            `json:"blockers,omitempty"` // review: why done is refused
	RecordIDs []string            `json:"record_ids,omitempty"`
	Gate      *GateState          `json:"gate,omitempty"`
	Proposal  *ProposalSummary    `json:"proposal,omitempty"`
	// Report is a report an agent handed back that nobody has promoted to a file yet.
	Report *InboxReportInfo `json:"report,omitempty"`
	// Request is a change request waiting for the architect or a human to accept or decline it.
	Request *RequestView `json:"request,omitempty"`
	// NodeIDs lists every node a decision or proposal touches.
	NodeIDs []NodeID `json:"node_ids,omitempty"`
}

// InboxReportInfo describes an unpromoted report: its title and the paths it could be promoted to.
type InboxReportInfo struct {
	Title        string   `json:"title"`
	By           string   `json:"by,omitempty"`
	Deliverables []string `json:"deliverables"`
}

// InboxOptions narrows the list. Assignee is "", "human" or "agent"; NodeID keeps rows that
// name that node.
type InboxOptions struct {
	Assignee string
	NodeID   NodeID
}

// Inbox lists everything waiting on a person or an agent, most blocking first, then decisions,
// owner questions, findings, text drift, reviews, gates and proposals, then blocker findings
// before lesser ones. The same list backs GET /inbox and the list_inbox tool.
func (idx *Index) Inbox(opts InboxOptions) ([]InboxRow, error) {
	if a := opts.Assignee; a != "" && a != AssigneeHuman && a != AssigneeAgent {
		return nil, fmt.Errorf("%w: assignee must be human or agent", ErrLedger)
	}
	plan, err := BuildOrder(idx, "")
	if err != nil {
		return nil, err
	}
	items := map[NodeID]BuildItem{}
	for _, it := range plan.Order {
		items[it.ID] = it
	}
	findings, decisions, err := idx.OpenLedgerItems()
	if err != nil {
		return nil, err
	}
	blockers, err := idx.DoneBlockers()
	if err != nil {
		return nil, err
	}
	stale, err := idx.TextStaleAll()
	if err != nil {
		return nil, err
	}
	all, err := idx.ReadLedger("")
	if err != nil {
		return nil, err
	}
	ownerReason := map[string]string{}
	for _, r := range all {
		if r.Kind == LedgerFindingStatus {
			ownerReason[r.Ref] = r.Reason
		}
	}
	proposals, err := idx.ListProposals()
	if err != nil {
		return nil, err
	}

	names := map[NodeID]string{}
	deliverables := map[NodeID][]string{}
	idx.mu.Lock()
	for id, n := range idx.Nodes {
		if n != nil {
			names[id] = n.Name
			deliverables[id] = cloneStrings(n.Deliverables)
		}
	}
	idx.mu.Unlock()
	promoted := map[string]bool{}
	for _, r := range all {
		if r.Kind == LedgerPromotion {
			promoted[r.Ref] = true
		}
	}
	nameOf := func(id NodeID) string {
		if n, ok := names[id]; ok {
			return n
		}
		return string(id)
	}
	blocksOf := func(id NodeID) int { return items[id].BlocksCount }

	var rows []InboxRow
	for i := range findings {
		f := findings[i]
		row := InboxRow{Kind: InboxFinding, Key: f.ID, NodeID: f.NodeID, NodeName: nameOf(f.NodeID), Assignee: AssigneeHuman,
			BlocksCount: blocksOf(f.NodeID), At: f.At, Severity: f.Severity, Text: f.Text, Finding: &f}
		switch {
		case f.Current == FindingNeedsOwner:
			row.Kind, row.Reason = InboxOwner, ownerReason[f.ID]
		case f.Assignee == AssigneeAgent:
			row.Assignee = AssigneeAgent
		}
		rows = append(rows, row)
	}
	for i := range decisions {
		d := decisions[i]
		ids := []NodeID{}
		if d.NodeID != "" {
			ids = append(ids, d.NodeID)
		}
		for _, a := range d.Affects {
			if a != d.NodeID {
				ids = append(ids, a)
			}
		}
		row := InboxRow{Kind: InboxDecision, Key: d.ID, Assignee: AssigneeHuman, At: d.At, Text: d.Question, Decision: &d, NodeIDs: ids, NodeName: "Project"}
		if len(ids) > 0 {
			row.NodeID, row.NodeName = ids[0], nameOf(ids[0])
		}
		for _, id := range ids {
			if b := blocksOf(id); b > row.BlocksCount {
				row.BlocksCount = b
			}
		}
		rows = append(rows, row)
	}
	for id, recs := range stale {
		rows = append(rows, InboxRow{Kind: InboxSync, Key: "sync:" + string(id), NodeID: id, NodeName: nameOf(id), Assignee: AssigneeHuman,
			BlocksCount: blocksOf(id), Text: "Spec or contract disagrees with a recorded finding or decision", RecordIDs: recs})
	}
	for _, it := range plan.Order {
		if it.Done {
			continue
		}
		if it.Status == StatusNeedsReview {
			rows = append(rows, InboxRow{Kind: InboxReview, Key: "review:" + string(it.ID), NodeID: it.ID, NodeName: it.Name, Assignee: AssigneeHuman,
				BlocksCount: it.BlocksCount, Text: "Awaiting review", Blockers: blockers[it.ID]})
		}
		for _, g := range it.HumanGates {
			if g.Cleared {
				continue
			}
			g := g
			rows = append(rows, InboxRow{Kind: InboxGate, Key: fmt.Sprintf("gate:%s:%d", it.ID, g.Index), NodeID: it.ID, NodeName: it.Name, Assignee: AssigneeHuman,
				BlocksCount: it.BlocksCount, Text: strings.TrimSpace(g.Kind + " " + g.Note), Gate: &g})
		}
	}
	for _, r := range all {
		if r.Kind != LedgerReport || promoted[r.ID] || r.NodeID == "" || idxNodeMissing(names, r.NodeID) {
			continue
		}
		who := firstNonEmptyStr(r.Actor, r.By)
		rows = append(rows, InboxRow{Kind: InboxReport, Key: r.ID, NodeID: r.NodeID, NodeName: nameOf(r.NodeID), Assignee: AssigneeHuman,
			BlocksCount: blocksOf(r.NodeID), At: r.At, Text: r.Title, Report: &InboxReportInfo{Title: r.Title, By: who, Deliverables: deliverables[r.NodeID]}})
	}
	for _, v := range requestViews(all) {
		if v.Status != RequestOpen {
			continue
		}
		v := v
		row := InboxRow{Kind: InboxRequest, Key: v.ID, NodeID: v.To, NodeName: nameOf(v.To), Assignee: AssigneeHuman, At: v.At, Text: v.Text, Request: &v, NodeIDs: []NodeID{v.To, v.From}}
		row.BlocksCount = blocksOf(v.From)
		if b := blocksOf(v.To); b > row.BlocksCount {
			row.BlocksCount = b
		}
		rows = append(rows, row)
	}
	for i := range proposals {
		p := proposals[i]
		seen := map[NodeID]bool{}
		var ids []NodeID
		for _, op := range p.Operations {
			if id := NodeID(op.NodeID); id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		text := p.Summary
		if text == "" {
			text = fmt.Sprintf("%d operation(s)", len(p.Operations))
		}
		row := InboxRow{Kind: InboxProposal, Key: p.ID, Assignee: AssigneeHuman, At: p.CreatedAt, Text: text, Proposal: &p, NodeIDs: ids, NodeName: "Proposal"}
		if len(ids) > 0 {
			row.NodeID, row.NodeName = ids[0], nameOf(ids[0])
		}
		rows = append(rows, row)
	}

	out := rows[:0]
	for _, r := range rows {
		if opts.Assignee != "" && r.Assignee != opts.Assignee {
			continue
		}
		if opts.NodeID != "" && r.NodeID != opts.NodeID && !inboxNamesNode(r.NodeIDs, opts.NodeID) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.BlocksCount != b.BlocksCount {
			return a.BlocksCount > b.BlocksCount
		}
		if a.Kind != b.Kind {
			return inboxKindRank[a.Kind] < inboxKindRank[b.Kind]
		}
		if a.Kind == InboxFinding || a.Kind == InboxOwner {
			if ra, rb := severityRank(a.Severity), severityRank(b.Severity); ra != rb {
				return ra < rb
			}
		}
		return a.Key < b.Key
	})
	if out == nil {
		out = []InboxRow{}
	}
	return out, nil
}

func severityRank(s string) int {
	if r, ok := inboxSeverityRank[s]; ok {
		return r
	}
	return 3
}

func inboxNamesNode(ids []NodeID, id NodeID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func idxNodeMissing(names map[NodeID]string, id NodeID) bool {
	_, ok := names[id]
	return !ok
}

func firstNonEmptyStr(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
