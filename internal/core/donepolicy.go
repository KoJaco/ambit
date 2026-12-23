package core

import (
	"encoding/json"
	"fmt"
	"strings"
)

const configKeyDonePolicy = "done_policy"

// RoleArchitect is the session role that may mark nodes done under the done policy. It is the
// same word the MCP server's --role flag uses. A role is a label a session declares, not an
// authenticated identity (ADR 0018).
const RoleArchitect = "architect"

// DonePolicy is config.json "done_policy". It is set by a human only, and is off by default.
type DonePolicy struct {
	// ArchitectMayMarkDone lets an architect session set done on a needs_review node, when an
	// approve review by someone other than the node's committers is on the ledger and the
	// evidence has no failed, unrunnable or missing line (see UpdateStatusAs).
	ArchitectMayMarkDone bool `json:"architect_may_mark_done"`
}

func (idx *Index) parseDonePolicy(obj map[string]jsonRaw) DonePolicy {
	raw, ok := obj[configKeyDonePolicy]
	if !ok || isNull(raw) {
		return DonePolicy{}
	}
	var p DonePolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		idx.warn("config.json", fmt.Sprintf("%s must be an object like {\"architect_may_mark_done\": true}; ignoring", configKeyDonePolicy))
		return DonePolicy{}
	}
	return p
}

// DonePolicyNow returns the policy as loaded.
func (idx *Index) DonePolicyNow() DonePolicy {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.DonePolicy
}

// SetDonePolicy writes the policy to config.json. Only human surfaces (the CLI, HTTP) call
// it; no MCP tool does. Turning it off removes the key.
func (idx *Index) SetDonePolicy(p DonePolicy) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	var v any
	if p.ArchitectMayMarkDone {
		v = DonePolicy{ArchitectMayMarkDone: true}
	}
	return idx.setConfigKeysLocked(map[string]any{configKeyDonePolicy: v})
}

// StatusCaller says who is setting a status over MCP. Empty means a human surface or a
// default session, which gets the completion policy's ordinary rules.
type StatusCaller struct {
	Role  string
	Actor string
}

// architectEvidence is what an architect done needs from git and the readiness read, taken
// before the index lock because both run git.
type architectEvidence struct {
	committers map[string]bool
	// unknown says who committed cannot be told: no attributed commits, or one without an actor.
	unknown bool
	lines      []ReadinessLine
	err        error
}

func (idx *Index) gatherArchitectEvidence(id NodeID) architectEvidence {
	ev := architectEvidence{committers: map[string]bool{}}
	att, err := idx.NodeAttribution(idx.Dir, id, "")
	if err != nil {
		ev.err = err
		return ev
	}
	if len(att.Commits) == 0 {
		// On trunk after a merge there is nothing past the merge-base: use the merge record's range.
		if recs, rerr := idx.ReadLedger(id); rerr == nil {
			for i := len(recs) - 1; i >= 0; i-- {
				if recs[i].Kind == LedgerMerge && recs[i].CommitRange != nil && recs[i].CommitRange.Base != "" {
					if a2, aerr := idx.NodeAttribution(idx.Dir, id, recs[i].CommitRange.Base); aerr == nil {
						att = a2
					}
					break
				}
			}
		}
	}
	if len(att.Commits) == 0 {
		ev.unknown = true
	}
	for _, c := range att.Commits {
		if strings.TrimSpace(c.Actor) == "" {
			ev.unknown = true
		}
		for _, a := range strings.Split(c.Actor, ",") {
			if a = strings.TrimSpace(a); a != "" {
				ev.committers[a] = true
			}
		}
	}
	rd, err := idx.Readiness(ReadinessOptions{Root: idx.Dir, NodeID: id})
	if err != nil {
		ev.err = err
		return ev
	}
	ev.lines = rd.Lines
	return ev
}

// UpdateStatusAs is UpdateStatusGated for a caller with a declared role.
//
// An implementer session (any role but architect) gets the completion policy's rules and may
// not mark done a node whose effective releases_on is accepted: that acceptance is the
// architect's. An architect session gets the same rules too, unless done_policy
// architect_may_mark_done is on and the status is done. Then the node must be in needs_review
// and: no open milestones, the ledger gate passes (approve review, passing verify, no open
// blocker finding or decision), the latest approve review names an actor other than every
// actor that committed for the node, and no evidence line failed, could not run, or is
// missing for scope, verify or an edge. Stale evidence never blocks. A refusal lists what is
// missing. Humans use the HTTP surface and are not gated here.
func (idx *Index) UpdateStatusAs(id NodeID, status Status, caller StatusCaller) error {
	if status != StatusDone {
		return idx.UpdateStatusGated(id, status)
	}
	idx.mu.Lock()
	_ = idx.reload()
	architect := caller.Role == RoleArchitect && idx.DonePolicy.ArchitectMayMarkDone
	idx.mu.Unlock()
	var ev architectEvidence
	if architect {
		ev = idx.gatherArchitectEvidence(id)
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if err := idx.reload(); err != nil {
		return err
	}
	if err := idx.stageGateLocked(status); err != nil {
		return err
	}
	if architect && idx.DonePolicy.ArchitectMayMarkDone {
		if err := idx.architectDoneLocked(id, ev); err != nil {
			return err
		}
	} else {
		if n := idx.Nodes[id]; n != nil && effectiveReleasesOn(idx.activeMethodLocked(), n) == ReleasesAccepted && caller.Role != RoleArchitect {
			return fmt.Errorf("%w: node %q releases on acceptance; set needs_review instead and the architect will mark it done", ErrCompletionGate, id)
		}
		if err := idx.completionGateLocked(id, status); err != nil {
			return err
		}
	}
	return idx.updateLocked(id, UpdateInput{Status: &status})
}

func (idx *Index) architectDoneLocked(id NodeID, ev architectEvidence) error {
	n := idx.Nodes[id]
	if n == nil {
		return nil
	}
	var why []string
	if n.Status != StatusNeedsReview {
		why = append(why, fmt.Sprintf("the node is %s; it must be needs_review", n.Status))
	}
	if open := openMilestones(n); len(open) > 0 {
		why = append(why, "milestones not done ("+strings.Join(open, ", ")+")")
	}
	blockers, err := idx.ledgerBlockersLocked(id)
	if err != nil {
		return err
	}
	why = append(why, blockers...)
	all, err := idx.readLedgerLocked(id)
	if err != nil {
		return err
	}
	var review *LedgerRecord
	for i := range all {
		if all[i].Kind == LedgerReview {
			review = &all[i]
		}
	}
	switch {
	case review == nil:
		why = append(why, "no review is recorded; another actor must approve it")
	case review.Verdict != VerdictApprove:
		why = append(why, "the latest review is not an approve")
	case review.Actor == "":
		why = append(why, "the approving review names no actor (write it through an MCP session or `ambit ledger post review --actor`)")
	case ev.committers[review.Actor]:
		why = append(why, fmt.Sprintf("the approving review was written by %q, who also committed for this node; another actor must review", review.Actor))
	}
	if ev.unknown && ev.err == nil {
		why = append(why, "cannot tell who committed for this node (no attributed commits, or a commit without Ambit-Actor); install the hook with AMBIT_ACTOR set")
	}
	if ev.err != nil {
		why = append(why, "evidence could not be read: "+ev.err.Error())
	}
	for _, l := range ev.lines {
		switch {
		case l.State == "fail" || l.State == "not_runnable":
			why = append(why, strings.TrimSpace(fmt.Sprintf("%s %s", l.Kind, l.Name))+": "+l.State)
		case l.SelfReported && !l.Corroborated && l.State == CheckPass && (l.Kind == LineVerify || l.Kind == LineScope || l.Kind == LineDeliverables):
			why = append(why, strings.TrimSpace(fmt.Sprintf("%s %s", l.Kind, l.Name))+": only an agent's own report; run it with ambit (run_verify, ambit ledger observe) or post it from CI")
		case l.State == ReadinessMissing && (l.Kind == LineVerify || l.Kind == LineScope || l.Kind == LineEdge):
			why = append(why, strings.TrimSpace(fmt.Sprintf("%s %s", l.Kind, l.Name))+": no evidence recorded")
		}
	}
	if len(why) > 0 {
		return fmt.Errorf("%w: node %q cannot be done: %s", ErrCompletionGate, id, strings.Join(why, "; "))
	}
	return nil
}
