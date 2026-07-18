package store

import (
	"context"
	"testing"
)

func TestMailboxIDStableAcrossLookups(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	id1, err := s.MailboxID(ctx, "acct", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.MailboxID(ctx, "acct", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("expected the same id on repeated lookups, got %q and %q", id1, id2)
	}
}

func TestMailboxIDDistinctPerName(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	id1, _ := s.MailboxID(ctx, "acct", "INBOX")
	id2, _ := s.MailboxID(ctx, "acct", "Sent")
	if id1 == id2 {
		t.Fatal("expected distinct mailboxes to get distinct ids")
	}
}

func TestRenameMailboxIDPreservesID(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	before, err := s.MailboxID(ctx, "acct", "Projects")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RenameMailboxID(ctx, "acct", "Projects", "Archive/Projects"); err != nil {
		t.Fatal(err)
	}
	after, err := s.MailboxID(ctx, "acct", "Archive/Projects")
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("expected id to survive rename: before=%q after=%q", before, after)
	}

	// The old name should no longer resolve to a row (it points at the
	// new name now), so a fresh lookup mints a new id rather than reusing
	// the renamed mailbox's id.
	stale, err := s.MailboxID(ctx, "acct", "Projects")
	if err != nil {
		t.Fatal(err)
	}
	if stale == before {
		t.Fatal("expected the old name to no longer resolve to the renamed mailbox's id")
	}
}

func TestMailboxNameByID(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	id, err := s.MailboxID(ctx, "acct", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	name, found, err := s.MailboxNameByID(ctx, "acct", id)
	if err != nil {
		t.Fatal(err)
	}
	if !found || name != "INBOX" {
		t.Fatalf("got name=%q found=%v, want INBOX/true", name, found)
	}

	_, found, err = s.MailboxNameByID(ctx, "acct", "nonexistent-id")
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("expected not found for an unknown id")
	}
}

func TestMailboxIDScopedPerAccount(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	id1, _ := s.MailboxID(ctx, "acct1", "INBOX")
	id2, _ := s.MailboxID(ctx, "acct2", "INBOX")
	if id1 == id2 {
		t.Fatal("expected the same mailbox name in different accounts to get distinct ids")
	}
}
