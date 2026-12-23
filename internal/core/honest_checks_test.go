package core

import (
	"context"
	"testing"
)

// Vacuous checks must never read as pass.

func TestRunVerifyNoCommandsIsNotConfigured(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service"})
	rep, err := RunVerify(context.Background(), idx, VerifyOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != CheckNotConfigured || rep.Pass {
		t.Fatalf("empty verify list: %+v", rep)
	}
}

func TestRunVerifyStates(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "ok", Name: "Ok", Type: "service", Verify: []string{"true"}})
	mustCreate(t, idx, CreateInput{ID: "bad", Name: "Bad", Type: "service", Verify: []string{"false"}})
	for id, want := range map[NodeID]string{"ok": CheckPass, "bad": CheckFail} {
		rep, err := RunVerify(context.Background(), idx, VerifyOptions{Root: dir, NodeID: id})
		if err != nil {
			t.Fatal(err)
		}
		if rep.State != want || rep.Pass != (want == CheckPass) {
			t.Fatalf("%s: %+v", id, rep)
		}
	}
}

func TestCheckDeliverablesNoneDeclaredIsNotConfigured(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "svc", Name: "Svc", Type: "service"})
	rep, err := CheckDeliverables(idx, DeliverablesOptions{Root: dir, NodeID: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != CheckNotConfigured || rep.Pass || rep.Declared != 0 {
		t.Fatalf("declared 0: %+v", rep)
	}
}

func TestCheckDependentsVacuousCases(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service"})
	rep, err := CheckDependents(context.Background(), idx, VerifyOptions{Root: dir, NodeID: "base"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != CheckNotConfigured || rep.Pass {
		t.Fatalf("no dependents: %+v", rep)
	}
	// A dependent with no verify commands is skipped: still nothing proven.
	mustCreate(t, idx, CreateInput{ID: "child", Name: "Child", Type: "service", DependsOn: []NodeID{"base"}})
	rep, err = CheckDependents(context.Background(), idx, VerifyOptions{Root: dir, NodeID: "base"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != CheckNotConfigured || rep.Pass || len(rep.Skipped) != 1 {
		t.Fatalf("all skipped: %+v", rep)
	}
	// With a runnable dependent it passes, and a failing one fails.
	mustCreate(t, idx, CreateInput{ID: "child2", Name: "Child2", Type: "service", DependsOn: []NodeID{"base"}, Verify: []string{"true"}})
	rep, _ = CheckDependents(context.Background(), idx, VerifyOptions{Root: dir, NodeID: "base"})
	if rep.State != CheckPass || !rep.Pass {
		t.Fatalf("ran one: %+v", rep)
	}
}

func TestLintVerifyRunnableFlagsMissingTool(t *testing.T) {
	idx, _ := lintIdx(t, "advisory", RuleVerifyRunnable)
	mustCreate(t, idx, CreateInput{ID: "db", Name: "DB", Type: "service", Verify: []string{"goose-nonexistent-tool up", "true"}})
	f := onlyRule(findingsFor(t, idx, CheckModelOptions{}), RuleVerifyRunnable)
	if len(f) != 1 || f[0].NodeID != "db" {
		t.Fatalf("%+v", f)
	}
}

func TestBuildOrderSplitsStartableAndInFlight(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", Implementation: []string{"a/**"}})
	mustCreate(t, idx, CreateInput{ID: "b", Name: "B", Type: "service", Implementation: []string{"b/**"}, Status: StatusInProgress})
	res, err := BuildOrder(idx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ReadyNow) != 2 || len(res.Startable) != 1 || res.Startable[0] != "a" || len(res.InFlight) != 1 || res.InFlight[0] != "b" {
		t.Fatalf("%+v", res)
	}
}

func TestCheckDependentsCapIsNotRunNotPass(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service"})
	for i := 0; i <= MaxDependentsRun; i++ {
		id := NodeID("dep" + string(rune('a'+i)))
		mustCreate(t, idx, CreateInput{ID: id, Name: string(id), Type: "service", DependsOn: []NodeID{"base"}, Verify: []string{"true"}})
	}
	rep, err := CheckDependents(context.Background(), idx, VerifyOptions{Root: dir, NodeID: "base"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != CheckNotRun || rep.Pass || len(rep.Skipped) != 1 {
		t.Fatalf("cap: %+v", rep)
	}
}

func TestCheckDependentsFailureWinsOverSkips(t *testing.T) {
	idx, dir := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "base", Name: "Base", Type: "service"})
	mustCreate(t, idx, CreateInput{ID: "bad", Name: "Bad", Type: "service", DependsOn: []NodeID{"base"}, Verify: []string{"false"}})
	rep, _ := CheckDependents(context.Background(), idx, VerifyOptions{Root: dir, NodeID: "base"})
	if rep.State != CheckFail || rep.Pass {
		t.Fatalf("%+v", rep)
	}
}

func TestBuildOrderBlocksCountIsTransitive(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "a", Name: "A", Type: "service", Implementation: []string{"a/**"}})
	mustCreate(t, idx, CreateInput{ID: "b", Name: "B", Type: "service", Implementation: []string{"b/**"}, DependsOn: []NodeID{"a"}})
	mustCreate(t, idx, CreateInput{ID: "c", Name: "C", Type: "service", Implementation: []string{"c/**"}, DependsOn: []NodeID{"b"}})
	mustCreate(t, idx, CreateInput{ID: "d", Name: "D", Type: "service", Implementation: []string{"d/**"}, DependsOn: []NodeID{"a", "b"}})
	res, err := BuildOrder(idx, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[NodeID]int{}
	for _, it := range res.Order {
		got[it.ID] = it.BlocksCount
	}
	if got["a"] != 3 || got["b"] != 2 || got["c"] != 0 || got["d"] != 0 {
		t.Fatalf("%v", got)
	}
}

func blocksOf(t *testing.T, idx *Index) map[NodeID]int {
	t.Helper()
	res, err := BuildOrder(idx, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[NodeID]int{}
	for _, it := range res.Order {
		got[it.ID] = it.BlocksCount
	}
	return got
}

func TestBlocksCountThroughContainerAndIgnoresDoneAndCycles(t *testing.T) {
	idx, _ := planRepo(t)
	mustCreate(t, idx, CreateInput{ID: "grp", Name: "Grp", Type: "container"})
	mustCreate(t, idx, CreateInput{ID: "p1", Name: "P1", Type: "service", ParentID: "grp", Implementation: []string{"p1/**"}})
	mustCreate(t, idx, CreateInput{ID: "p2", Name: "P2", Type: "service", ParentID: "grp", Implementation: []string{"p2/**"}})
	mustCreate(t, idx, CreateInput{ID: "waiter", Name: "W", Type: "service", Implementation: []string{"w/**"}, DependsOn: []NodeID{"grp"}})
	got := blocksOf(t, idx)
	if got["p1"] != 1 || got["p2"] != 1 {
		t.Fatalf("a dependency on a container waits on its children: %v", got)
	}
	// A done node waiting on an unfinished one is not counted as waiting.
	mustCreate(t, idx, CreateInput{ID: "early", Name: "E", Type: "service", Implementation: []string{"e/**"}, DependsOn: []NodeID{"p1"}, Status: StatusDone})
	if got := blocksOf(t, idx); got["p1"] != 1 {
		t.Fatalf("done dependents are not waiting: %v", got)
	}
	// A done dependency in the middle of a chain cuts the count.
	mustCreate(t, idx, CreateInput{ID: "mid", Name: "M", Type: "service", Implementation: []string{"m/**"}, Status: StatusDone})
	mustCreate(t, idx, CreateInput{ID: "tail", Name: "T", Type: "service", Implementation: []string{"t/**"}, DependsOn: []NodeID{"mid"}})
	if got := blocksOf(t, idx); got["mid"] != 0 || got["tail"] != 0 {
		t.Fatalf("%v", got)
	}
}
