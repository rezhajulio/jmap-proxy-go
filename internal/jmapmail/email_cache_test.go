package jmapmail

import (
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

func TestCachedEmailRoundTrip(t *testing.T) {
	orig := imapsync.Email{
		MailboxName:  "INBOX",
		UID:          42,
		Flags:        []imap.Flag{imap.FlagSeen, imap.FlagFlagged},
		InternalDate: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		Size:         1234,
		Envelope: &imap.Envelope{
			Date:      time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC),
			Subject:   "Hello",
			MessageID: "abc@example.com",
			InReplyTo: []string{"parent@example.com"},
			From:      []imap.Address{{Name: "Alice", Mailbox: "alice", Host: "example.com"}},
			To:        []imap.Address{{Mailbox: "bob", Host: "example.com"}},
		},
		HasAttachment: true,
	}

	ce := cachedEmailFromIMAP(orig)
	got := imapEmailFromCached("INBOX", ce)

	if got.UID != orig.UID || got.Size != orig.Size || got.HasAttachment != orig.HasAttachment {
		t.Fatalf("basic fields not preserved: got %+v", got)
	}
	if !got.InternalDate.Equal(orig.InternalDate) {
		t.Fatalf("internalDate not preserved: got %v want %v", got.InternalDate, orig.InternalDate)
	}
	if len(got.Flags) != 2 {
		t.Fatalf("flags not preserved: %v", got.Flags)
	}
	if got.Envelope.Subject != "Hello" || got.Envelope.MessageID != "abc@example.com" {
		t.Fatalf("envelope not preserved: %+v", got.Envelope)
	}
	if len(got.Envelope.From) != 1 || got.Envelope.From[0].Mailbox != "alice" {
		t.Fatalf("from address not preserved: %+v", got.Envelope.From)
	}
	if len(got.Envelope.To) != 1 || got.Envelope.To[0].Mailbox != "bob" {
		t.Fatalf("to address not preserved: %+v", got.Envelope.To)
	}
	if len(got.Envelope.InReplyTo) != 1 || got.Envelope.InReplyTo[0] != "parent@example.com" {
		t.Fatalf("inReplyTo not preserved: %v", got.Envelope.InReplyTo)
	}
}

func TestCachedEmailNilEnvelope(t *testing.T) {
	orig := imapsync.Email{MailboxName: "INBOX", UID: 1}
	ce := cachedEmailFromIMAP(orig)
	if ce.Subject != "" || ce.MessageID != "" {
		t.Fatalf("expected zero-value envelope fields for nil envelope, got %+v", ce)
	}
}

func TestMergeMailboxCacheDropsExpunged(t *testing.T) {
	prior := []store.CachedEmail{{UID: 1}, {UID: 2}, {UID: 3}}
	current := map[uint32]bool{1: true, 3: true} // uid 2 expunged
	merged := mergeMailboxCache(prior, nil, current)

	if len(merged) != 2 {
		t.Fatalf("expected 2 surviving entries, got %d: %+v", len(merged), merged)
	}
	for _, ce := range merged {
		if ce.UID == 2 {
			t.Fatal("expunged uid 2 should not survive merge")
		}
	}
}

func TestMergeMailboxCacheUpsertsChanged(t *testing.T) {
	prior := []store.CachedEmail{{UID: 1, Subject: "old"}}
	changed := []imapsync.Email{{UID: 1, Envelope: &imap.Envelope{Subject: "new"}}, {UID: 2, Envelope: &imap.Envelope{Subject: "brand new"}}}
	current := map[uint32]bool{1: true, 2: true}

	merged := mergeMailboxCache(prior, changed, current)
	byUID := map[uint32]store.CachedEmail{}
	for _, ce := range merged {
		byUID[ce.UID] = ce
	}
	if len(merged) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(merged))
	}
	if byUID[1].Subject != "new" {
		t.Fatalf("expected uid 1 updated to 'new', got %q", byUID[1].Subject)
	}
	if byUID[2].Subject != "brand new" {
		t.Fatalf("expected uid 2 added, got %+v", byUID[2])
	}
}

func TestFlagsRoundTrip(t *testing.T) {
	flags := []imap.Flag{imap.FlagSeen, "CustomFlag"}
	got := stringsToFlags(flagsToStrings(flags))
	if len(got) != 2 || got[0] != imap.FlagSeen || got[1] != "CustomFlag" {
		t.Fatalf("flags round trip failed: %v", got)
	}
}

func TestAddressesRoundTripEmpty(t *testing.T) {
	if addressesToCached(nil) != nil {
		t.Fatal("expected nil for empty address list")
	}
	if addressesFromCached(nil) != nil {
		t.Fatal("expected nil for empty cached address list")
	}
}
