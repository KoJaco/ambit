package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ReadinessMissing is the state of an evidence line nobody has recorded anything for.
const ReadinessMissing = "missing"

// Evidence line kinds.
const (
	LineScope        = "scope"
	LineDeliverables = "deliverables"
	LineDrift        = "drift"
	LineVerify       = "verify"
	LineEdge         = "edge"
	LineReview       = "review"
	LineFindings     = "findings"
	LineDecisions    = "decisions"
	LineTextSync     = "text_sync"
	LineClaim        = "claim"
	LineMerge        = "merge"
	LineRequest      = "request"
	LineContract     = "contract"
)

// ReadinessOptions selects what Readiness reads.
type ReadinessOptions struct {
	// Root is where .arch lives and the default checkout.
	Root string
	// FilesDir reads another checkout (a git worktree) of the same repository.
	FilesDir string
	NodeID   NodeID
	// Base is the git ref attribution starts from; empty finds the merge-base with trunk.
	Base string
}

// ReadinessLine is one piece of evidence about a node: what was last observed, at which
// commit, whether the code it is about has changed since, and whether a reader accepted that.
type ReadinessLine struct {
	Kind string `json:"kind"`
	// Name tells apart lines of one kind: the verify command, the dependent node.
	Name string `json:"name,omitempty"`
	// State is pass, fail, not_configured or not_runnable as recorded, or missing when nothing
	// was ever recorded. Ambit does not weigh lines against each other.
	State      string `json:"state"`
	RecordID   string `json:"record_id,omitempty"`
	ObservedAt string `json:"observed_at,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Dirty      bool   `json:"dirty,omitempty"`
	By         string `json:"by,omitempty"`
	Milestone  string `json:"milestone,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// Origin is where the observation came from (ambit, ci or agent). SelfReported is true for
	// an agent-posted one; Corroborated says an ambit or ci observation of the same check at
	// the same commit passed too.
	Origin       string `json:"origin,omitempty"`
	SelfReported bool   `json:"self_reported,omitempty"`
	Corroborated bool   `json:"corroborated,omitempty"`
	Staleness
	Acknowledged *Acknowledgement `json:"acknowledged,omitempty"`
}

// Readiness is what the ledger says about a node right now. It runs nothing and records
// nothing, and has no overall verdict: read the lines.
type Readiness struct {
	NodeID NodeID `json:"node_id"`
	// Head is the commit of the checkout that was read.
	Head string `json:"head,omitempty"`
	// Range is the node's attributed commits (Ambit-Node trailers) on this branch.
	Range *CommitRange    `json:"attribution_range,omitempty"`
	Lines []ReadinessLine `json:"lines"`
	// Unmet lists, as plain sentences, the lines that are missing, failed, not runnable or
	// stale and not acknowledged. It is a list of facts, not a verdict.
	Unmet []string `json:"unmet"`
	// DoneBlockers are the reasons update_node_status done would be refused now.
	DoneBlockers []string `json:"done_blockers"`
	// MaySet is the completion policy's advice for finishing the node.
	MaySet CompletionAdvice `json:"may_set"`
	// Release says whether this node frees its dependents yet and why.
	Release    ReleaseState         `json:"release"`
	Milestones []ReadinessMilestone `json:"milestones,omitempty"`
	Warnings   []string             `json:"warnings"`
}

// ReleaseState is a node's release policy and where it stands. State is released_by_done,
// released_by_merge, awaiting_merge (policy merged, no merge record yet) or awaiting_acceptance
// (policy accepted, status not done).
type ReleaseState struct {
	Policy      string `json:"policy"`
	State       string `json:"state"`
	MergeRecord string `json:"merge_record,omitempty"`
	MergeCommit string `json:"merge_commit,omitempty"`
}

// ReadinessMilestone is one milestone of the node with what is attributed to it.
type ReadinessMilestone struct {
	ID      string          `json:"id"`
	Label   string          `json:"label,omitempty"`
	Status  string          `json:"status,omitempty"`
	Scope   []string        `json:"scope,omitempty"`
	Commits []string        `json:"commits"`
	Lines   []ReadinessLine `json:"lines"`
	Unmet   []string        `json:"unmet"`
}

// recordState is the state of a ledger record read as evidence: an observation's own state, or
// the mapped result of a schema-1 verify_run or edge_proof.
func recordState(r LedgerRecord) string {
	if r.State != "" {
		return r.State
	}
	switch r.Result {
	case VerifyPassed:
		return CheckPass
	case VerifyFailed, VerifyTimeout:
		return CheckFail
	case VerifyNotRunnable:
		return ObsNotRunnable
	}
	return CheckNotConfigured
}

// globsFor says which files make a line of this kind stale. Scope compares the branch with
// the node's scope, so a change to any file can matter; deliverables also depend on the
// deliverable paths, and drift on the implementation globs, wherever those are.
func globsFor(kind string, n *Node, base []string) []string {
	switch kind {
	case LineScope:
		return []string{"**"}
	case LineDeliverables:
		return append(append([]string{}, base...), n.Deliverables...)
	case LineDrift:
		return append(append([]string{}, base...), n.Implementation...)
	}
	return base
}

// Readiness reads the evidence for one node. See Readiness (the type).
func (idx *Index) Readiness(opts ReadinessOptions) (Readiness, error) {
	rd := Readiness{NodeID: opts.NodeID, Lines: []ReadinessLine{}, Unmet: []string{}, DoneBlockers: []string{}, Warnings: []string{}}
	root := opts.Root
	if root == "" {
		root = idx.Dir
	}
	dir, err := checkoutDir(root, opts.FilesDir)
	if err != nil {
		return rd, err
	}
	// Attribution takes the index lock itself, so it runs first.
	att, aerr := idx.NodeAttribution(dir, opts.NodeID, opts.Base)
	if aerr != nil {
		return rd, aerr
	}
	rd.Range = att.Range
	rd.Warnings = append(rd.Warnings, att.Warnings...)
	judge := newStaleJudge(dir)
	rd.Head = judge.headSHA()
	if dirty, _ := judge.tree(); dirty {
		rd.Warnings = append(rd.Warnings, "the working tree has uncommitted changes")
	}

	// Everything that needs the index is read under the lock; the git questions about how old
	// each line is run after it is released, so a slow checkout never holds up other calls.
	var jobs []func()
	var lines []*ReadinessLine
	type msRows struct {
		m     ReadinessMilestone
		lines []*ReadinessLine
	}
	var msRowsList []*msRows
	idx.mu.Lock()
	n := idx.Nodes[opts.NodeID]
	if n == nil {
		idx.mu.Unlock()
		return rd, fmt.Errorf("%w: %q", ErrNotFound, opts.NodeID)
	}
	all, err := idx.readLedgerLocked("")
	if err != nil {
		idx.mu.Unlock()
		return rd, err
	}
	sum, err := idx.ledgerSummaryLocked(opts.NodeID)
	if err != nil {
		idx.mu.Unlock()
		return rd, err
	}
	acks := acknowledgementsFor(all)
	scope := EffectiveScope(n)
	node := *n // read after the lock: only its slices are shared, and nothing mutates them in place

	// bound turns a record into a line; its age is judged later against globs.
	bound := func(kind, name string, r LedgerRecord, base []string) *ReadinessLine {
		l := &ReadinessLine{Kind: kind, Name: name, State: recordState(r), RecordID: r.ID, ObservedAt: r.At, Commit: r.Commit,
			Dirty: r.Dirty, By: r.By, Milestone: r.Milestone, Reason: r.Reason, Origin: r.Origin}
		if r.Origin == OriginAgent {
			l.SelfReported = true
			l.Corroborated = corroborated(all, r)
		}
		switch kind {
		case LineReview:
			l.State = CheckPass
			if r.Verdict != VerdictApprove {
				l.State = CheckFail
			}
			l.Detail, l.Reason = r.Verdict, firstLine(r.Text)
		case LineContract:
			l.State, l.Detail = CheckPass, ContractConfirmed
		case LineClaim:
			l.Reason = r.Text
			l.State = CheckPass
			var gone []string
			for _, p := range r.Paths {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
					gone = append(gone, p)
				}
			}
			switch {
			case len(r.Paths) == 0:
				l.State, l.Reason = CheckNotConfigured, "the claim names no paths, so nothing could be checked against the checkout"
			case len(gone) > 0:
				l.State, l.Reason = CheckFail, "claimed paths that do not exist: "+strings.Join(gone, ", ")
			}
		}
		var ack *Acknowledgement
		if a, ok := acks[r.ID]; ok {
			ack = &a
			l.Acknowledged = ack
		}
		globs := globsFor(kind, &node, base)
		rec := r
		jobs = append(jobs, func() {
			l.Staleness = judge.judge(rec.Commit, rec.Dirty, rec.DiffHash, globs)
			applyAcknowledgementWith(&l.Staleness, ack, judge, globs)
		})
		return l
	}
	missing := func(kind, name, why string) *ReadinessLine {
		return &ReadinessLine{Kind: kind, Name: name, State: ReadinessMissing, Reason: why}
	}
	add := func(l *ReadinessLine) { lines = append(lines, l) }
	for _, src := range []struct{ kind, source, why string }{
		{LineScope, ObsScope, "no scope observation recorded (ambit ledger observe --source scope)"},
		{LineDeliverables, ObsDeliverables, "no deliverables observation recorded (ambit ledger observe --source deliverables)"},
		{LineDrift, ObsDrift, "no drift observation recorded (ambit ledger observe --source drift)"},
	} {
		if r := latestObservation(all, opts.NodeID, src.source); r != nil {
			add(bound(src.kind, "", *r, scope))
		} else {
			add(missing(src.kind, "", src.why))
		}
	}

	// Verify: one line per configured command.
	if len(n.Verify) == 0 {
		add(&ReadinessLine{Kind: LineVerify, State: CheckNotConfigured, Reason: "the node has no verify commands, so nothing proves it works"})
	}
	latest := map[string]LedgerRecord{}
	for _, r := range sum.LatestVerify {
		latest[r.Command] = r
	}
	for _, c := range n.Verify {
		if r, ok := latest[c]; ok {
			add(bound(LineVerify, c, r, scope))
		} else {
			add(missing(LineVerify, c, "this command has not been run (run_verify)"))
		}
	}

	// Edges: one line per dependent that has verify commands.
	proofs := map[NodeID]LedgerRecord{}
	for _, r := range sum.EdgeProofs {
		proofs[r.From] = r
	}
	for _, d := range idx.directDependentsLocked(opts.NodeID) {
		dn := idx.Nodes[d]
		if dn == nil || len(dn.Verify) == 0 {
			continue
		}
		if r, ok := proofs[d]; ok {
			add(bound(LineEdge, string(d), r, append(append([]string{}, scope...), EffectiveScope(dn)...)))
		} else {
			add(missing(LineEdge, string(d), fmt.Sprintf("%s depends on this node and its verify commands were not run against it (check_dependents)", d)))
		}
	}

	// Review.
	if r := sum.LatestReview; r != nil {
		add(bound(LineReview, "", *r, scope))
	} else if reviewRequiredFor(idx.activeMethodLocked(), n) || n.Risk == RiskHigh {
		add(missing(LineReview, "", "review is required and none was recorded"))
	}

	// Findings, decisions and text sync are what is open now.
	blockers := 0
	for _, f := range sum.OpenFindings {
		if f.Severity == SeverityBlocker {
			blockers++
		}
	}
	findings := &ReadinessLine{Kind: LineFindings, State: CheckPass, Detail: fmt.Sprintf("%d open, %d of them blockers", len(sum.OpenFindings), blockers)}
	if blockers > 0 {
		findings.State, findings.Reason = CheckFail, fmt.Sprintf("%d open blocker finding(s)", blockers)
	}
	add(findings)
	decisions := &ReadinessLine{Kind: LineDecisions, State: CheckPass, Detail: fmt.Sprintf("%d open", len(sum.OpenDecisions))}
	if len(sum.OpenDecisions) > 0 {
		decisions.State, decisions.Reason = CheckFail, fmt.Sprintf("%d unanswered decision(s)", len(sum.OpenDecisions))
	}
	add(decisions)
	if len(sum.TextStale) > 0 {
		add(&ReadinessLine{Kind: LineTextSync, State: CheckFail, Reason: "the node's spec or contract disagrees with the design (" + strings.Join(sum.TextStale, ", ") + ")"})
	}

	// Change requests this node filed with blocks_source wait on someone else: unmet until done or
	// declined. Advisory requests are not lines.
	for _, v := range requestViews(all) {
		if v.From != opts.NodeID || !v.BlocksSource {
			continue
		}
		l := &ReadinessLine{Kind: LineRequest, Name: string(v.To), RecordID: v.ID, State: CheckPass, Detail: v.Status}
		if !v.Closed() {
			l.State, l.Reason = CheckFail, fmt.Sprintf("waiting on %s: %s (%s)", v.To, v.Text, v.Status)
		} else if v.Status == RequestDeclined {
			l.Detail = "declined: " + v.Reason
		}
		add(l)
	}

	// Contract state: intended until a confirm matching the current contract exists, then
	// confirmed, and stale once files in scope change after it. A warning, never a gate.
	if !n.Contract.IsEmpty() {
		if rec := latestContractConfirm(all, opts.NodeID); rec != nil && rec.Artifact == idx.contractFingerprint(opts.NodeID, n.Contract) {
			add(bound(LineContract, "", *rec, scope))
		} else {
			add(&ReadinessLine{Kind: LineContract, State: CheckPass, Detail: ContractIntended, Reason: "the contract is intended, not yet confirmed in code (confirm_contract)"})
		}
	}

	// The latest claim and merge.
	var claim, merge *LedgerRecord
	for i := range all {
		r := all[i]
		if r.NodeID != opts.NodeID {
			continue
		}
		switch r.Kind {
		case LedgerClaim:
			claim = &all[i]
		case LedgerMerge:
			merge = &all[i]
		}
	}
	if claim != nil {
		add(bound(LineClaim, "", *claim, scope))
	}
	if merge != nil {
		l := &ReadinessLine{Kind: LineMerge, State: CheckPass, RecordID: merge.ID, ObservedAt: merge.At, Commit: merge.Commit, By: merge.By, Detail: merge.Branch}
		byID := map[string]LedgerRecord{}
		for _, r := range all {
			byID[r.ID] = r
		}
		if len(merge.ObservationIDs) == 0 {
			l.State, l.Reason = CheckNotConfigured, "the merge has no repo observations (set repo_verify in .arch/config.json)"
		}
		rank := map[string]int{CheckPass: 0, CheckNotConfigured: 1, ObsNotRunnable: 2, CheckFail: 3}
		worst := 0
		for _, id := range merge.ObservationIDs {
			if st := recordState(byID[id]); rank[st] > worst {
				worst = rank[st]
				l.State, l.Reason = st, fmt.Sprintf("repo observation %s is %s", id, st)
			}
		}
		add(l)
	}

	// Milestones: the commits whose Ambit-Milestone trailer names one, and the latest evidence
	// recorded for it, judged against its own globs when it has them.
	for _, m := range n.Milestones {
		row := &msRows{m: ReadinessMilestone{ID: m.ID, Label: m.Label, Status: m.Status, Scope: cloneStrings(m.Scope), Commits: []string{}, Lines: []ReadinessLine{}, Unmet: []string{}}}
		base := scope
		if len(m.Scope) > 0 {
			base = m.Scope
		}
		for _, c := range att.Commits {
			if c.Milestone == m.ID {
				row.m.Commits = append(row.m.Commits, c.Commit)
			}
		}
		latestBy := map[string]LedgerRecord{}
		var keys []string
		for _, r := range all {
			if r.NodeID != opts.NodeID || r.Milestone != m.ID {
				continue
			}
			kind, name := milestoneLineKind(r)
			if kind == "" {
				continue
			}
			key := kind + "\x00" + name
			if _, seen := latestBy[key]; !seen {
				keys = append(keys, key)
			}
			latestBy[key] = r
		}
		sort.Strings(keys)
		for _, key := range keys {
			r := latestBy[key]
			kind, name := milestoneLineKind(r)
			row.lines = append(row.lines, bound(kind, name, r, base))
		}
		msRowsList = append(msRowsList, row)
	}

	if idx.contractChangedLocked(n) {
		rd.Warnings = append(rd.Warnings, "a contract this node must honour changed after its status was last set; re-read get_context and re-check the implementation")
	}
	rd.DoneBlockers, err = idx.ledgerBlockersLocked(opts.NodeID)
	rd.MaySet = completionAdviceFor(idx.activeMethodLocked(), n)
	rd.Release = ReleaseState{Policy: effectiveReleasesOn(idx.activeMethodLocked(), n)}
	switch by, released := idx.releasedLocked()[opts.NodeID]; {
	case n.Status == StatusDone:
		rd.Release.State = "released_by_done"
	case released:
		rd.Release.State, rd.Release.MergeRecord = "released_by_merge", by
		for i := range all {
			if all[i].ID == by {
				rd.Release.MergeCommit = all[i].Commit
			}
		}
	case rd.Release.Policy == ReleasesMerged:
		rd.Release.State = "awaiting_merge"
	default:
		rd.Release.State = "awaiting_acceptance"
	}
	idx.mu.Unlock()
	if err != nil {
		return rd, err
	}
	if rd.DoneBlockers == nil {
		rd.DoneBlockers = []string{}
	}

	for _, job := range jobs {
		job()
	}
	for _, l := range lines {
		rd.Lines = append(rd.Lines, *l)
		rd.Unmet = append(rd.Unmet, unmetSentences(*l)...)
	}
	for _, row := range msRowsList {
		for _, l := range row.lines {
			row.m.Lines = append(row.m.Lines, *l)
			row.m.Unmet = append(row.m.Unmet, unmetSentences(*l)...)
		}
		rd.Milestones = append(rd.Milestones, row.m)
	}
	return rd, nil
}

// unmetSentences says what is wrong with a line, if anything. Acknowledged staleness is not
// reported; a failure, a missing line or a command that could not run always is.
func unmetSentences(l ReadinessLine) []string {
	name := l.Kind
	if l.Name != "" {
		name += " " + l.Name
	}
	var out []string
	switch l.State {
	case ReadinessMissing:
		out = append(out, fmt.Sprintf("%s: %s", name, l.Reason))
	case CheckFail:
		out = append(out, fmt.Sprintf("%s: failed%s", name, because(l.Reason)))
	case ObsNotRunnable:
		out = append(out, fmt.Sprintf("%s: could not run%s", name, because(l.Reason)))
	}
	if l.Staleness.Stale && l.State != ReadinessMissing {
		out = append(out, fmt.Sprintf("%s: stale, %s", name, l.Staleness.Reason))
	}
	if l.Staleness.Unknown && l.State != ReadinessMissing {
		out = append(out, fmt.Sprintf("%s: age unknown, %s", name, l.Staleness.Reason))
	}
	sort.Strings(out)
	return out
}

func because(reason string) string {
	if reason == "" {
		return ""
	}
	return " (" + reason + ")"
}

// milestoneLineKind maps a record that names a milestone to the kind and name of the line that
// shows it, or "" for a record kind that is not evidence about the work.
func milestoneLineKind(r LedgerRecord) (kind, name string) {
	switch effectiveKind(r) {
	case LedgerVerifyRun:
		return LineVerify, r.Command
	case LedgerEdgeProof:
		return LineEdge, string(r.From)
	case LedgerObservation:
		switch r.Source {
		case ObsVerify:
			return LineVerify, r.Command
		case ObsEdge:
			return LineEdge, string(r.From)
		case ObsRepo:
			return "", ""
		}
		return r.Source, ""
	case LedgerClaim:
		return LineClaim, ""
	case LedgerReview:
		return LineReview, ""
	}
	return "", ""
}

// corroborated reports whether an observation that ambit ran or CI posted says the same check
// passed at the same commit as an agent's own observation r.
func corroborated(all []LedgerRecord, r LedgerRecord) bool {
	if r.Commit == "" {
		return false
	}
	for _, o := range all {
		if o.Kind != LedgerObservation || o.ID == r.ID || o.NodeID != r.NodeID || o.Source != r.Source {
			continue
		}
		if (o.Origin == OriginAmbit || o.Origin == OriginCI) && o.Commit == r.Commit && o.Command == r.Command && recordState(o) == CheckPass {
			return true
		}
	}
	return false
}
