package jmapmail

import (
	"context"
	"testing"

	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

func testCallContext(t *testing.T) *jmapserver.CallContext {
	t.Helper()
	r := testResolver(t)
	values := map[string]any{}
	WithStore(values, r.store)
	return &jmapserver.CallContext{AccountID: r.account, Values: values}
}

func TestComputeQueryChangesNoOpWhenStateUnchanged(t *testing.T) {
	ctx := testCallContext(t)
	args := queryChangesArgs{SinceQueryState: "s0"}
	got, err := computeQueryChanges(ctx, "mailbox", args, "s0", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	result := got.(queryChangesResult)
	if len(result.Removed) != 0 || len(result.Added) != 0 {
		t.Fatalf("expected no changes, got %+v", result)
	}
	if result.NewQueryState != "s0" {
		t.Fatalf("unexpected newQueryState: %s", result.NewQueryState)
	}
}

func TestComputeQueryChangesUnknownStateReturnsCannotCalculate(t *testing.T) {
	ctx := testCallContext(t)
	args := queryChangesArgs{SinceQueryState: "never-seen"}
	_, err := computeQueryChanges(ctx, "mailbox", args, "current", []string{"a"})
	if err == nil {
		t.Fatal("expected an error for an unknown sinceQueryState")
	}
	me, ok := err.(*jmapserver.MethodErrorValue)
	if !ok || me.Type != "cannotCalculateChanges" {
		t.Fatalf("expected cannotCalculateChanges, got %v", err)
	}
}

func TestComputeQueryChangesAddedAndRemoved(t *testing.T) {
	ctx := testCallContext(t)
	s, err := storeFromContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// s0 -> s1: "new" created, "gone" destroyed.
	if err := s.RecordTransition(context.Background(), ctx.AccountID, "mailbox", "s0", "s1", []string{"new"}, nil, []string{"gone"}); err != nil {
		t.Fatal(err)
	}

	args := queryChangesArgs{SinceQueryState: "s0"}
	// Current live result contains "new" (still matches the query) but not "gone".
	got, err := computeQueryChanges(ctx, "mailbox", args, "s1", []string{"new", "other"})
	if err != nil {
		t.Fatal(err)
	}
	result := got.(queryChangesResult)

	foundAdded := false
	for _, a := range result.Added {
		if a.ID == "new" {
			foundAdded = true
			if a.Index != 0 {
				t.Fatalf("expected new at index 0, got %d", a.Index)
			}
		}
	}
	if !foundAdded {
		t.Fatalf("expected 'new' in added, got %+v", result.Added)
	}

	foundRemoved := false
	for _, r := range result.Removed {
		if r == "gone" {
			foundRemoved = true
		}
	}
	if !foundRemoved {
		t.Fatalf("expected 'gone' in removed, got %v", result.Removed)
	}
	if result.NewQueryState != "s1" {
		t.Fatalf("unexpected newQueryState: %s", result.NewQueryState)
	}
}

func TestComputeQueryChangesTooManyChanges(t *testing.T) {
	ctx := testCallContext(t)
	s, err := storeFromContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordTransition(context.Background(), ctx.AccountID, "mailbox", "s0", "s1", []string{"a", "b", "c"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	max := 1
	args := queryChangesArgs{SinceQueryState: "s0", MaxChanges: &max}
	_, err = computeQueryChanges(ctx, "mailbox", args, "s1", []string{"a", "b", "c"})
	if err == nil {
		t.Fatal("expected tooManyChanges error")
	}
	me, ok := err.(*jmapserver.MethodErrorValue)
	if !ok || me.Type != "tooManyChanges" {
		t.Fatalf("expected tooManyChanges, got %v", err)
	}
}
