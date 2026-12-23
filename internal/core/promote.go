package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PromoteOptions says which report to write out and where. Only the architect role and a
// human (the HTTP surface) call PromoteReport: a scoped session cannot write files.
type PromoteOptions struct {
	ReportID string
	// Path is repo-relative and must be, or sit under, a deliverable the report's node declares.
	Path string
	// Overwrite lets a differing existing file be replaced. Humans only.
	Overwrite       bool
	By, Actor, Role string
}

// PromoteReport writes a report's body to a deliverable path and records the promotion. The
// file is the report text exactly (with a closing newline). An identical file already there
// is not rewritten and not recorded twice.
func (idx *Index) PromoteReport(o PromoteOptions) (LedgerRecord, error) {
	rep, err := idx.FindLedger(o.ReportID)
	if err != nil {
		return LedgerRecord{}, err
	}
	if rep.Kind != LedgerReport {
		return LedgerRecord{}, fmt.Errorf("%w: %q is a %s record, not a report", ErrLedger, o.ReportID, rep.Kind)
	}
	clean, err := cleanRelPath("promote", o.Path)
	if err != nil || clean == "" || strings.ContainsAny(clean, "*?[]{}") || clean == ".arch" || strings.HasPrefix(clean, ".arch/") {
		return LedgerRecord{}, fmt.Errorf("%w: promote path %q must be an exact repo-relative file path (not under .arch)", ErrLedger, o.Path)
	}
	idx.mu.Lock()
	n := idx.Nodes[rep.NodeID]
	var declared []string
	if n != nil {
		declared = cloneStrings(n.Deliverables)
	}
	root := idx.Dir
	idx.mu.Unlock()
	if n == nil {
		return LedgerRecord{}, fmt.Errorf("%w: the report's node %q no longer exists", ErrLedger, rep.NodeID)
	}
	if !underDeliverable(clean, declared) {
		return LedgerRecord{}, fmt.Errorf("%w: %s is not one of node %s's deliverables (%s)", ErrLedger, clean, rep.NodeID, strings.Join(declared, ", "))
	}
	body := rep.Text
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	sum := sha256.Sum256([]byte(body))
	hash := "sha256:" + hex.EncodeToString(sum[:])
	abs, err := safeJoin(root, clean)
	if err != nil {
		return LedgerRecord{}, err
	}
	same := false
	if existing, rerr := os.ReadFile(abs); rerr == nil {
		if string(existing) == body {
			same = true
		} else if !o.Overwrite {
			return LedgerRecord{}, fmt.Errorf("%w: %s already exists with different content; a human can promote with overwrite", ErrLedger, clean)
		}
	}
	if !same {
		if err := writeAtomic(abs, []byte(body)); err != nil {
			return LedgerRecord{}, err
		}
	}
	// One record per (report, path, content): promoting the same thing again returns it.
	all, err := idx.ReadLedger(rep.NodeID)
	if err != nil {
		return LedgerRecord{}, err
	}
	for _, r := range all {
		if r.Kind == LedgerPromotion && r.Ref == rep.ID && len(r.Paths) == 1 && r.Paths[0] == clean && r.Artifact == hash {
			return r, nil
		}
	}
	return idx.AppendLedger(LedgerRecord{Kind: LedgerPromotion, Ref: rep.ID, Paths: []string{clean}, Artifact: hash, By: o.By, Actor: o.Actor, Role: o.Role})
}

func underDeliverable(p string, declared []string) bool {
	for _, d := range declared {
		d = strings.TrimSuffix(toSlash(strings.TrimSpace(d)), "/")
		if d != "" && (p == d || strings.HasPrefix(p, d+"/")) {
			return true
		}
	}
	return false
}

// safeJoin joins a clean repo-relative path to root and refuses a result that, once symbolic
// links on the existing part of the path are resolved, leaves root.
func safeJoin(root, rel string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(realRoot, filepath.FromSlash(rel))
	probe := filepath.Dir(abs)
	for {
		if _, err := os.Lstat(probe); err == nil {
			break
		}
		next := filepath.Dir(probe)
		if next == probe {
			break
		}
		probe = next
	}
	real, err := filepath.EvalSymlinks(probe)
	if err != nil {
		return "", err
	}
	if real != realRoot && !strings.HasPrefix(real, realRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s resolves outside the repository", ErrLedger, rel)
	}
	if fi, err := os.Lstat(abs); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: %s is a symbolic link", ErrLedger, rel)
	}
	return abs, nil
}
