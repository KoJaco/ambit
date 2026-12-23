package core

import (
	"path/filepath"
	"sort"
)

// ledgerRenames maps node ids a node used to have to the id it has now. A record filed under
// an old id stays in its old directory (records are never rewritten); a reader resolves the id
// through the renames that happened after the record was written. A node later recreated under
// the old id is therefore not mistaken for the renamed one: only records older than the rename
// move.
type ledgerRenames struct {
	list []LedgerRecord // rename records, oldest first
}

// readRenamesLocked loads the rename records, which live in the project directory.
func (idx *Index) readRenamesLocked() (ledgerRenames, error) {
	recs, err := idx.readLedgerDirLocked(filepath.Join(idx.ledgerDir(), LedgerProject))
	if err != nil {
		return ledgerRenames{}, err
	}
	var rn ledgerRenames
	for _, r := range recs {
		if r.Kind == LedgerRename {
			rn.list = append(rn.list, r)
		}
	}
	sort.Slice(rn.list, func(i, j int) bool {
		if rn.list[i].At != rn.list[j].At {
			return rn.list[i].At < rn.list[j].At
		}
		return rn.list[i].ID < rn.list[j].ID
	})
	return rn, nil
}

// idsFor lists the ids whose directories can hold records of node: the node itself and every
// id it was renamed from, however many renames ago.
func (rn ledgerRenames) idsFor(node NodeID) []NodeID {
	ids := []NodeID{node}
	seen := map[NodeID]bool{node: true}
	for changed := true; changed; {
		changed = false
		for _, r := range rn.list {
			if seen[r.To] && !seen[r.From] {
				seen[r.From] = true
				ids = append(ids, r.From)
				changed = true
			}
		}
	}
	return ids
}

func (rn ledgerRenames) id(n NodeID, at string) NodeID {
	for _, r := range rn.list {
		if n == r.From && at < r.At {
			n = r.To
		}
	}
	return n
}

// resolve rewrites the node ids of r (in memory only) to the ids the nodes have now.
func (rn ledgerRenames) resolve(r *LedgerRecord) {
	if len(rn.list) == 0 || r.Kind == LedgerRename {
		return
	}
	r.NodeID = rn.id(r.NodeID, r.At)
	r.From, r.To = rn.id(r.From, r.At), rn.id(r.To, r.At)
	r.Affects = rn.ids(r.Affects, r.At)
	r.Serves = rn.ids(r.Serves, r.At)
	if len(r.TextHashes) > 0 {
		next := make(map[NodeID]string, len(r.TextHashes))
		for k, v := range r.TextHashes {
			next[rn.id(k, r.At)] = v
		}
		r.TextHashes = next
	}
}

func (rn ledgerRenames) ids(in []NodeID, at string) []NodeID {
	if len(in) == 0 {
		return in
	}
	out := make([]NodeID, len(in))
	for i, n := range in {
		out[i] = rn.id(n, at)
	}
	return out
}
