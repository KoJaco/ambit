package core

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ledgerRenames maps node ids a node used to have to the id it has now. A record filed under
// an old id stays in its old directory (records are never rewritten); a reader resolves the id
// through the renames that happened after the record was written. A node later recreated under
// the old id is therefore not mistaken for the renamed one: only records older than the rename
// move.
type ledgerRenames struct {
	list []LedgerRecord // rename records, oldest first
	// alive says whether a node id exists now. A record written under an old id after the
	// rename (by a worktree that had not seen it) still belongs to the renamed node.
	alive func(NodeID) bool
}

// renameRecordFiles lists the rename record files in the project ledger directory.
func (idx *Index) renameRecordFiles() map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(idx.ledgerDir(), LedgerProject))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), "-"+string(LedgerRename)+"-") {
			out[e.Name()] = true
		}
	}
	return out
}

// removeRenameRecordsExcept deletes rename records that are not in keep: a rolled-back
// accept must not leave an alias for a rename that did not happen.
func (idx *Index) removeRenameRecordsExcept(keep map[string]bool) error {
	for name := range idx.renameRecordFiles() {
		if keep[name] {
			continue
		}
		path := filepath.Join(idx.ledgerDir(), LedgerProject, name)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		delete(idx.ledgerCache, path)
	}
	return nil
}

// readRenamesLocked loads the rename records, which live in the project directory.
func (idx *Index) readRenamesLocked() (ledgerRenames, error) {
	recs, err := idx.readLedgerDirLocked(filepath.Join(idx.ledgerDir(), LedgerProject))
	if err != nil {
		return ledgerRenames{}, err
	}
	rn := ledgerRenames{alive: func(n NodeID) bool { return idx.Nodes[n] != nil }}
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
	// An id that no longer exists but was renamed away: the record was written after the
	// rename by a checkout that had not seen it. Follow the rename. An id that exists again
	// (a node recreated under the old name) is left alone.
	for hops := 0; hops < len(rn.list) && rn.alive != nil && !rn.alive(n); hops++ {
		moved := false
		for _, r := range rn.list {
			if n == r.From {
				n, moved = r.To, true
				break
			}
		}
		if !moved {
			break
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
