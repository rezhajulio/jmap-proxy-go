package store

import (
	"context"
	"testing"
	"time"
)

func TestPutGetMailboxSync(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	sync := MailboxSync{
		UIDValidity:   123,
		HighestModSeq: 456,
		Emails: []CachedEmail{
			{
				UID:          1,
				Flags:        []string{"\\Seen"},
				InternalDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				Size:         100,
				Subject:      "Hello",
				MessageID:    "abc@example.com",
				From:         []CachedAddress{{Mailbox: "alice", Host: "example.com"}},
			},
		},
	}
	if err := s.PutMailboxSync(ctx, "acct", "INBOX", sync); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetMailboxSync(ctx, "acct", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	if got.UIDValidity != 123 || got.HighestModSeq != 456 {
		t.Fatalf("unexpected sync point: %+v", got)
	}
	if len(got.Emails) != 1 || got.Emails[0].Subject != "Hello" {
		t.Fatalf("unexpected emails: %+v", got.Emails)
	}
}

func TestGetMailboxSyncNotFound(t *testing.T) {
	s := testStoreForChangelog(t)
	_, err := s.GetMailboxSync(context.Background(), "acct", "INBOX")
	if err != ErrNotFound {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestPutMailboxSyncOverwrites(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	if err := s.PutMailboxSync(ctx, "acct", "INBOX", MailboxSync{UIDValidity: 1, HighestModSeq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutMailboxSync(ctx, "acct", "INBOX", MailboxSync{UIDValidity: 1, HighestModSeq: 2}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetMailboxSync(ctx, "acct", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	if got.HighestModSeq != 2 {
		t.Fatalf("expected overwrite to stick, got highestModSeq=%d", got.HighestModSeq)
	}
}

func TestMailboxSyncScopedPerAccountAndMailbox(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	if err := s.PutMailboxSync(ctx, "acct1", "INBOX", MailboxSync{UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutMailboxSync(ctx, "acct1", "Sent", MailboxSync{UIDValidity: 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutMailboxSync(ctx, "acct2", "INBOX", MailboxSync{UIDValidity: 3}); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetMailboxSync(ctx, "acct1", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	if got.UIDValidity != 1 {
		t.Fatalf("got UIDValidity %d, want 1", got.UIDValidity)
	}
}
