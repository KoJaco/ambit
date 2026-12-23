package core

import "testing"

func TestSharedPathsAreAllowedAndOwnedForDrift(t *testing.T) {
	idx, _ := ledgerNode(t, func(in *CreateInput) { in.Implementation = []string{"svc/**"}; in.Scope = []string{"svc/**"} })
	res, err := CheckScope("svc", []string{"go.mod", "other/x.go", "svc/a.go"}, idx)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Kind != KindViolation || res[1].Kind != KindViolation {
		t.Fatalf("before declaring: %+v", res)
	}
	if changed, err := idx.AddSharedPath("go.{mod,sum}"); err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if again, _ := idx.AddSharedPath("go.{mod,sum}"); again {
		t.Fatal("adding twice must not duplicate")
	}
	if _, err := idx.AddSharedPath("[bad"); err == nil {
		t.Fatal("an invalid glob is refused")
	}
	res, _ = CheckScope("svc", []string{"go.mod", "other/x.go", "svc/a.go"}, idx)
	if res[0].Kind != KindShared || res[1].Kind != KindViolation || res[2].Kind != KindAllowed {
		t.Fatalf("after declaring: %+v", res)
	}
	if idx.sharedOwnerOf("go.sum") != SharedOwner || idx.sharedOwnerOf("other/x.go") != "" {
		t.Fatal("shared owner")
	}
	v, problems, warnings, err := idx.scopeViolations("svc", []string{"go.mod", "other/x.go"})
	if err != nil || len(v) != 1 || v[0].Path != "other/x.go" || len(problems) != 1 || len(warnings) != 1 {
		t.Fatalf("%+v %v %v %v", v, problems, warnings, err)
	}
	rep, err := driftLocked(&Index{Order: idx.Order, Nodes: idx.Nodes, SharedPaths: idx.SharedPaths}, []string{"go.mod", "svc/a.go"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Unowned) != 0 {
		t.Fatalf("a shared path is owned: %+v", rep.Unowned)
	}
}
