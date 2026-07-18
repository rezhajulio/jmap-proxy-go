package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func testStoreForChangelog(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestWalkChangesSingleTransition(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s0", "s1", []string{"m1"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	created, updated, destroyed, newState, hasMore, found, err := s.WalkChanges(ctx, "acct", "mailbox", "s0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected found=true")
	}
	if hasMore {
		t.Fatal("expected hasMore=false")
	}
	if newState != "s1" {
		t.Fatalf("got newState %q, want s1", newState)
	}
	if !reflect.DeepEqual(created, []string{"m1"}) {
		t.Fatalf("got created %v", created)
	}
	if len(updated) != 0 || len(destroyed) != 0 {
		t.Fatalf("expected no updated/destroyed, got %v %v", updated, destroyed)
	}
}

func TestWalkChangesChainsMultipleTransitions(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s0", "s1", []string{"m1"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s1", "s2", nil, []string{"m1"}, nil); err != nil {
		t.Fatal(err)
	}

	created, updated, _, newState, _, found, err := s.WalkChanges(ctx, "acct", "mailbox", "s0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected found=true")
	}
	if newState != "s2" {
		t.Fatalf("got newState %q, want s2", newState)
	}
	if !reflect.DeepEqual(created, []string{"m1"}) || !reflect.DeepEqual(updated, []string{"m1"}) {
		t.Fatalf("got created=%v updated=%v", created, updated)
	}
}

func TestWalkChangesNotFound(t *testing.T) {
	s := testStoreForChangelog(t)
	_, _, _, _, _, found, err := s.WalkChanges(context.Background(), "acct", "mailbox", "unknown-state", 0)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("expected found=false for a state never seen")
	}
}

func TestWalkChangesRespectsMaxChanges(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s0", "s1", []string{"m1", "m2"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s1", "s2", []string{"m3"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	created, _, _, newState, hasMore, found, err := s.WalkChanges(ctx, "acct", "mailbox", "s0", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected found=true")
	}
	if !hasMore {
		t.Fatal("expected hasMore=true when capped by maxChanges")
	}
	if newState != "s1" {
		t.Fatalf("got newState %q, want s1 (stopped before the second transition)", newState)
	}
	if len(created) != 2 {
		t.Fatalf("got created %v, want 2 ids from the first transition", created)
	}
}
