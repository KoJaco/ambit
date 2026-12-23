package core

import (
	"fmt"
	"strings"
)

// A node's contract is a statement of intent until someone confirms the code implements it.
// The state is derived from the ledger, never stored on the node.
const (
	ContractIntended  = "intended"
	ContractConfirmed = "confirmed"
	ContractStale     = "stale"
)

func latestContractConfirm(all []LedgerRecord, id NodeID) *LedgerRecord {
	var out *LedgerRecord
	for i := range all {
		if all[i].Kind == LedgerContractConfirm && all[i].NodeID == id {
			out = &all[i]
		}
	}
	return out
}

// ContractState is where a node's contract stands: intended (no confirm, or the contract
// changed since), confirmed, or stale (files in scope changed since the confirmed commit).
type ContractState struct {
	State  string `json:"state"`
	Commit string `json:"commit,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// contractStateLocked judges a node's contract against the checkout at dir. The caller holds
// the lock. An empty contract has no state.
func (idx *Index) contractStateLocked(n *Node, all []LedgerRecord, dir string) ContractState {
	rec := latestContractConfirm(all, n.ID)
	if rec == nil || rec.Artifact != idx.contractFingerprint(n.ID, n.Contract) {
		return ContractState{State: ContractIntended}
	}
	st := stalenessOf(dir, rec.Commit, rec.Dirty, rec.DiffHash, EffectiveScope(n))
	if st.Stale {
		return ContractState{State: ContractStale, Commit: rec.Commit, Reason: st.Reason}
	}
	return ContractState{State: ContractConfirmed, Commit: rec.Commit}
}

// contractNote is the sentence the brief puts under the contract heading.
func (idx *Index) contractNote(n *Node, all []LedgerRecord) string {
	s := idx.contractStateLocked(n, all, idx.Dir)
	switch s.State {
	case ContractConfirmed:
		return fmt.Sprintf("(confirmed in code at %s)", short(s.Commit))
	case ContractStale:
		return fmt.Sprintf("(confirmed at %s, but files in scope changed since: %s)", short(s.Commit), strings.TrimSpace(s.Reason))
	}
	return "(intended, not yet in code: build to it, then confirm_contract)"
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
