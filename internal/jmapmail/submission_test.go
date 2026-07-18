package jmapmail

import (
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

func TestSubmissionSetStateStableRegardlessOfOrder(t *testing.T) {
	subs := []store.Submission{{ID: "a"}, {ID: "b"}}
	s1 := submissionSetState(subs)
	s2 := submissionSetState([]store.Submission{subs[1], subs[0]})
	if s1 != s2 {
		t.Fatalf("state should not depend on input order: %s vs %s", s1, s2)
	}
}

func TestSubmissionSetStateChangesWithMembership(t *testing.T) {
	a := submissionSetState([]store.Submission{{ID: "a"}})
	b := submissionSetState([]store.Submission{{ID: "a"}, {ID: "b"}})
	if a == b {
		t.Fatal("state should change when membership changes")
	}
}

func TestFromStoredSubmission(t *testing.T) {
	sub := store.Submission{
		ID:         "s1",
		EmailID:    "e1",
		IdentityID: "i1",
		ThreadID:   "t1",
		MailFrom:   "from@example.com",
		RcptTo:     []string{"to@example.com"},
		SendAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UndoStatus: "final",
	}
	es := fromStoredSubmission(sub)
	if es.ID != "s1" || es.EmailID != "e1" || es.UndoStatus != "final" {
		t.Fatalf("unexpected conversion: %+v", es)
	}
	if es.Envelope == nil || es.Envelope.MailFrom.Email != "from@example.com" {
		t.Fatalf("unexpected envelope: %+v", es.Envelope)
	}
	if len(es.Envelope.RcptTo) != 1 || es.Envelope.RcptTo[0].Email != "to@example.com" {
		t.Fatalf("unexpected rcptTo: %+v", es.Envelope.RcptTo)
	}
	if es.DSNBlobIDs == nil || es.MDNBlobIDs == nil {
		t.Fatal("expected empty (not nil) dsn/mdnBlobIds slices")
	}
}

func TestEnvelopeForUsesGivenEnvelope(t *testing.T) {
	identity := syntheticIdentity("me@example.com")
	given := &Envelope{
		MailFrom: EnvelopeAddress{Email: "explicit@example.com"},
		RcptTo:   []EnvelopeAddress{{Email: "rcpt@example.com"}},
	}
	mailFrom, rcptTo := envelopeFor(given, identity, nil)
	if mailFrom != "explicit@example.com" {
		t.Fatalf("expected explicit mailFrom, got %q", mailFrom)
	}
	if len(rcptTo) != 1 || rcptTo[0] != "rcpt@example.com" {
		t.Fatalf("unexpected rcptTo: %v", rcptTo)
	}
}

func TestEnvelopeForDerivesFromEmailHeaders(t *testing.T) {
	identity := syntheticIdentity("me@example.com")
	env := &imap.Envelope{
		To: []imap.Address{{Mailbox: "to", Host: "example.com"}},
		Cc: []imap.Address{{Mailbox: "cc", Host: "example.com"}},
	}
	mailFrom, rcptTo := envelopeFor(nil, identity, env)
	if mailFrom != "me@example.com" {
		t.Fatalf("expected identity email as mailFrom, got %q", mailFrom)
	}
	want := map[string]bool{"to@example.com": true, "cc@example.com": true}
	if len(rcptTo) != 2 {
		t.Fatalf("expected 2 recipients, got %v", rcptTo)
	}
	for _, r := range rcptTo {
		if !want[r] {
			t.Fatalf("unexpected recipient %q in %v", r, rcptTo)
		}
	}
}

func TestEnvelopeForDedupesRecipients(t *testing.T) {
	identity := syntheticIdentity("me@example.com")
	env := &imap.Envelope{
		To: []imap.Address{{Mailbox: "dup", Host: "example.com"}},
		Cc: []imap.Address{{Mailbox: "dup", Host: "example.com"}},
	}
	_, rcptTo := envelopeFor(nil, identity, env)
	if len(rcptTo) != 1 {
		t.Fatalf("expected deduped recipients, got %v", rcptTo)
	}
}

func TestContainsString(t *testing.T) {
	if !containsString([]string{"a", "b"}, "b") {
		t.Fatal("expected true")
	}
	if containsString([]string{"a", "b"}, "c") {
		t.Fatal("expected false")
	}
	if containsString(nil, "a") {
		t.Fatal("expected false for nil list")
	}
}
