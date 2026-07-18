package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"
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

// TestWalkChangesPrefersMostRecentOnStateCollision guards against a real
// bug: state tokens are content hashes, so the same value can legitimately
// recur (e.g. a flag is set then unset, returning to the exact prior
// content). Two different transitions can share the same from_state; the
// most recent one - not the oldest - is the one a client whose
// sinceState reflects that recurrence actually continues from.
func TestWalkChangesPrefersMostRecentOnStateCollision(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	// s0 -> s1 happened long ago (an unrelated, now-irrelevant change).
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s0", "stale-branch", []string{"old"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	// The state returns to s0 (e.g. a later revert), then moves on again -
	// this is the branch a client observing "s0" just now should follow.
	if err := s.RecordTransition(ctx, "acct", "mailbox", "s0", "fresh-branch", []string{"new"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	created, _, _, newState, _, found, err := s.WalkChanges(ctx, "acct", "mailbox", "s0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected found=true")
	}
	if newState != "fresh-branch" {
		t.Fatalf("got newState %q, want fresh-branch (the most recent transition from s0)", newState)
	}
	if !reflect.DeepEqual(created, []string{"new"}) {
		t.Fatalf("got created %v, want [new] from the fresh branch, not the stale one", created)
	}
}

// TestWalkChangesTerminatesOnCycle guards against a real hang: repeatedly
// toggling something back and forth (e.g. a flag on, then off, then on)
// revisits the same two content-hash states over and over, forming a
// cycle in the transition graph. WalkChanges must detect that and stop,
// not loop forever.
func TestWalkChangesTerminatesOnCycle(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	if err := s.RecordTransition(ctx, "acct", "mailbox", "off", "on", []string{"m1"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordTransition(ctx, "acct", "mailbox", "on", "off", nil, []string{"m1"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordTransition(ctx, "acct", "mailbox", "off", "on", []string{"m1"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	var found bool
	var walkErr error
	go func() {
		_, _, _, _, _, found, walkErr = s.WalkChanges(ctx, "acct", "mailbox", "off", 0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("WalkChanges did not terminate within 2s - infinite loop on a cyclic state graph")
	}
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	if !found {
		t.Fatal("expected found=true")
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
