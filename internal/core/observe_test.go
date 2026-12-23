package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestObserveScopeDeliverablesAndDrift(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}, Implementation: []string{"svc/**"},
		NodeExtras: NodeExtras{Deliverables: []string{"svc/README.md"}}})
	mustCreate(t, idx, CreateInput{ID: "other", Name: "Other", Type: "service", Scope: []string{"other/**"}, Implementation: []string{"other/**"}})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")

	obs := func(source string) LedgerRecord {
		t.Helper()
		r, err := idx.Observe(ObserveOptions{Root: dir, NodeID: "svc", Source: source, By: "t"})
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		return r
	}
	if r := obs(ObsScope); r.State != CheckNotConfigured || !strings.Contains(r.Reason, "nothing was checked") {
		t.Fatalf("nothing changed: nothing observed, never a pass: %+v", r)
	}
	commitFile(t, dir, "svc/a.go", "a", "work\n\nAmbit-Node: svc")
	if r := obs(ObsScope); r.State != CheckPass || r.Commit == "" || r.CommitRange == nil {
		t.Fatalf("in scope: %+v", r)
	}
	commitFile(t, dir, "other/b.go", "b", "stray")
	if r := obs(ObsScope); r.State != CheckFail || !strings.Contains(r.Reason, "other/b.go") {
		t.Fatalf("a file outside scope: %+v", r)
	}
	if r := obs(ObsDeliverables); r.State != CheckFail || !strings.Contains(r.Reason, "svc/README.md") {
		t.Fatalf("missing deliverable: %+v", r)
	}
	commitFile(t, dir, "svc/README.md", "hello", "docs")
	if r := obs(ObsDeliverables); r.State != CheckPass {
		t.Fatalf("deliverable present: %+v", r)
	}
	if r := obs(ObsDrift); r.State != CheckPass {
		t.Fatalf("drift: %+v", r)
	}
	if _, err := idx.Observe(ObserveOptions{Root: dir, NodeID: "svc", Source: "nope"}); !errors.Is(err, ErrLedger) {
		t.Fatalf("unknown source: %v", err)
	}
	recs, _ := idx.ReadLedger("svc")
	n := 0
	for _, r := range recs {
		if r.Kind == LedgerObservation {
			n++
		}
	}
	if n != 6 {
		t.Fatalf("every observation is recorded: %d", n)
	}
}

func TestObserveRepoRunsConfiguredCommandsAtTheMergeCommit(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service"})
	head := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
	// Nothing configured: one not_configured observation, never a pass.
	obs, err := idx.ObserveRepo(dir, "svc", head, "ci")
	if err != nil || len(obs) != 1 || obs[0].State != CheckNotConfigured || obs[0].Source != ObsRepo {
		t.Fatalf("%+v %v", obs, err)
	}
	if err := idx.SetConfigKeys(map[string]any{"repo_verify": []string{"true", "false"}}); err != nil {
		t.Fatal(err)
	}
	obs, err = idx.ObserveRepo(dir, "svc", head, "ci")
	if err != nil || len(obs) != 2 || obs[0].State != CheckPass || obs[1].State != CheckFail {
		t.Fatalf("%+v %v", obs, err)
	}
	// The merge record links the observations.
	m, err := idx.AppendLedger(LedgerRecord{Kind: LedgerMerge, NodeID: "svc", Commit: head, ObservationIDs: []string{obs[0].ID, obs[1].ID}})
	if err != nil || len(m.ObservationIDs) != 2 {
		t.Fatalf("%+v %v", m, err)
	}
	// A checkout that is not at the merge commit cannot vouch for it.
	commitFile(t, dir, "x.txt", "x", "later")
	if _, err := idx.ObserveRepo(dir, "svc", head, "ci"); !errors.Is(err, ErrLedger) {
		t.Fatalf("wrong checkout: %v", err)
	}
}

func TestObserveScopeOnTrunkAndDriftWithoutGlobsAreNotPasses(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}, Implementation: []string{"svc/**"}})
	mustCreate(t, idx, CreateInput{ID: "bare", Name: "Bare", Type: "service"})
	writeFile(t, filepath.Join(dir, "svc", "wip.go"), "x")
	r, err := idx.Observe(ObserveOptions{Root: dir, NodeID: "svc", Source: ObsScope})
	if err != nil || r.State != CheckNotConfigured || !strings.Contains(r.Reason, "committed work was not examined") {
		t.Fatalf("on trunk one uncommitted file must not read as a pass: %+v %v", r, err)
	}
	r, err = idx.Observe(ObserveOptions{Root: dir, NodeID: "bare", Source: ObsDrift})
	if err != nil || r.State != CheckNotConfigured {
		t.Fatalf("a node with no globs has nothing to drift against: %+v %v", r, err)
	}
	if _, err := idx.ObserveRepo(dir, "ghost", "HEAD", "ci"); !errors.Is(err, ErrLedger) {
		t.Fatalf("an unknown node is refused before any command runs: %v", err)
	}
}
