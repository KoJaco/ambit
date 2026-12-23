package core

// activeMethodForRelease is set in init so the lint rules (initialised before the method
// loader) can reach the build order without a package initialisation cycle.
var activeMethodForRelease func(*Index) *Method

func init() { activeMethodForRelease = func(idx *Index) *Method { return idx.activeMethodLocked() } }

// effectiveReleasesOn is when node n frees the nodes that depend on it: its own releases_on,
// or, when unset, accepted for a node that needs a human look (risk high, protected, human
// gates, review required) and merged for the rest.
func effectiveReleasesOn(m *Method, n *Node) string {
	if n.ReleasesOn == ReleasesMerged || n.ReleasesOn == ReleasesAccepted {
		return n.ReleasesOn
	}
	if n.Risk == RiskHigh || n.Protected || len(n.HumanGates) > 0 || (m != nil && reviewRequiredFor(m, n)) {
		return ReleasesAccepted
	}
	return ReleasesMerged
}

// releasedLocked lists the nodes that free their dependents by a merge record: effective
// releases_on is merged, the status is not done (done already releases), and a merge record
// names the node (rename aliases apply). The value is the newest merge record's id. Ambit does
// not weigh the merge's repo observations here; readiness shows them. A project that posts no
// merge records gets an empty map and behaves as before. Call with idx.mu held.
func (idx *Index) releasedLocked() map[NodeID]string {
	out := map[NodeID]string{}
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return out
	}
	m := activeMethodForRelease(idx)
	for _, r := range all {
		if r.Kind != LedgerMerge {
			continue
		}
		n := idx.Nodes[r.NodeID]
		if n == nil || len(idx.Children[r.NodeID]) > 0 || n.Status == StatusDone || effectiveReleasesOn(m, n) != ReleasesMerged {
			continue
		}
		out[r.NodeID] = r.ID
	}
	return out
}
