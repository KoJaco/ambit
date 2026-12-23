package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func commitFile(t *testing.T, dir, rel, body, msg string) string {
	t.Helper()
	writeFile(t, filepath.Join(dir, rel), body)
	gitCmd(t, dir, "add", "-A", "--", rel)
	gitCmd(t, dir, "commit", "-q", "-m", msg)
	return strings.TrimSpace(gitCmd(t, dir, "rev-parse", "HEAD"))
}

func TestNodeAttributionByTrailerWithScopeFallback(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}})
	mustCreate(t, idx, CreateInput{ID: "other", Name: "Other", Type: "service", Scope: []string{"other/**"}})
	mustCreate(t, idx, CreateInput{ID: "deps", Name: "Deps", Type: "service", Implementation: []string{"go.mod"}, NodeExtras: NodeExtras{Shared: true}})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")

	first := commitFile(t, dir, "svc/a.go", "a", "add a\n\nAmbit-Node: svc\nAmbit-Actor: implementer-1")
	commitFile(t, dir, "other/b.go", "b", "add b\n\nAmbit-Node: other")
	commitFile(t, dir, "svc/c.go", "c", "add c with no trailer")
	commitFile(t, dir, "docs/x.md", "x", "unrelated, no trailer")
	last := commitFile(t, dir, "go.mod", "module x\n", "bump\n\nAmbit-Node: svc\nAmbit-Milestone: ui")

	att, err := idx.NodeAttribution(dir, "svc", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(att.Commits) != 2 || att.Commits[0].Commit != first || att.Commits[1].Commit != last {
		t.Fatalf("attributed commits: %+v", att.Commits)
	}
	if att.Commits[0].Actor != "implementer-1" || att.Commits[1].Milestone != "ui" {
		t.Fatalf("trailers: %+v", att.Commits)
	}
	if att.Range == nil || att.Range.Head != last || att.Range.Base == "" {
		t.Fatalf("range: %+v", att.Range)
	}
	if len(att.Unattributed) != 1 || att.Unattributed[0].Files[0] != "svc/c.go" {
		t.Fatalf("scope-only commit without a trailer is listed, never counted: %+v", att.Unattributed)
	}
	if len(att.SharedTouched) != 1 || att.SharedTouched[0] != "go.mod" {
		t.Fatalf("shared file touched is reported: %+v", att.SharedTouched)
	}
}

func TestNodeAttributionWithoutTrunkOrOnTrunkWarns(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}})
	commitFile(t, dir, "svc/a.go", "a", "on trunk\n\nAmbit-Node: svc")
	att, err := idx.NodeAttribution(dir, "svc", "")
	if err != nil || len(att.Commits) != 0 || len(att.Warnings) == 0 {
		t.Fatalf("on trunk nothing is attributed and it says why: %+v %v", att, err)
	}
	first := strings.TrimSpace(gitCmd(t, dir, "rev-list", "--max-parents=0", "HEAD"))
	att, err = idx.NodeAttribution(dir, "svc", first)
	if err != nil || len(att.Commits) != 1 {
		t.Fatalf("an explicit base lists earlier commits: %+v %v", att, err)
	}
}

func TestObservationsCarryTheNodeCommitRange(t *testing.T) {
	idx, dir := planRepo(t)
	gitCmd(t, dir, "branch", "-M", "main")
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service", Scope: []string{"svc/**"}, Verify: []string{"true"}})
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "model")
	gitCmd(t, dir, "checkout", "-q", "-b", "work")
	head := commitFile(t, dir, "svc/a.go", "a", "add a\n\nAmbit-Node: svc")
	rep, _ := RunVerify(contextBG(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	rep.Dir = dir
	recs, err := idx.RecordVerifyRun(rep, "t")
	if err != nil || recs[0].CommitRange == nil || recs[0].CommitRange.Head != head {
		t.Fatalf("%+v %v", recs, err)
	}
}

func TestStampTrailersFallsBackToAssignmentAndSkipsMerges(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service"})
	t.Setenv("AMBIT_NODE", "")
	t.Setenv("AMBIT_ACTOR", "")
	msg := filepath.Join(t.TempDir(), "MSG")
	writeFile(t, msg, "subject\n")
	if err := StampTrailers(dir, msg, "message", nil); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, msg); strings.Contains(got, "Ambit-") {
		t.Fatalf("no env and no assignment: nothing stamped:\n%s", got)
	}
	if err := idx.SetAssignment("svc", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := StampTrailers(dir, msg, "merge", nil); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, msg); strings.Contains(got, "Ambit-") {
		t.Fatalf("merge messages are left alone:\n%s", got)
	}
	if err := StampTrailers(dir, msg, "message", nil); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, msg); !strings.Contains(got, "Ambit-Node: svc") {
		t.Fatalf("the assignment names the node:\n%s", got)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStampTrailersSkipsEmptyMessagesAndReplays(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service"})
	t.Setenv("AMBIT_NODE", "svc")
	empty := filepath.Join(t.TempDir(), "MSG")
	writeFile(t, empty, "\n# Please enter the commit message\n# Lines starting with '#' are ignored\n")
	if err := StampTrailers(dir, empty, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, empty); strings.Contains(got, "Ambit-") {
		t.Fatalf("an empty message stays empty so git can abort the commit:\n%s", got)
	}
	// A cherry-pick in progress is somebody else's commit being replayed.
	gitDir := strings.TrimSpace(gitCmd(t, dir, "rev-parse", "--git-dir"))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	writeFile(t, filepath.Join(gitDir, "CHERRY_PICK_HEAD"), "abc\n")
	msg := filepath.Join(t.TempDir(), "MSG2")
	writeFile(t, msg, "replayed commit\n")
	if err := StampTrailers(dir, msg, "message", nil); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, msg); strings.Contains(got, "Ambit-") {
		t.Fatalf("replayed commits are not stamped:\n%s", got)
	}
}

func TestNodeAttributionRefusesOptionLikeBase(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service"})
	for _, base := range []string{"--output=/tmp/x", "nope-not-a-ref"} {
		if _, err := idx.NodeAttribution(dir, "svc", base); err == nil {
			t.Fatalf("base %q must be refused", base)
		}
	}
}
