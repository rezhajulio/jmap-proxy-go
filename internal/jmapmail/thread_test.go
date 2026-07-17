package jmapmail

import (
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

func envelopeEmail(mailbox string, uid uint32, messageID string, inReplyTo []string, at time.Time) imapsync.Email {
	return imapsync.Email{
		MailboxName:  mailbox,
		UID:          uid,
		InternalDate: at,
		Envelope:     &imap.Envelope{MessageID: messageID, InReplyTo: inReplyTo},
	}
}

func TestThreadGraphGroupsReplyChain(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	emails := []imapsync.Email{
		envelopeEmail("INBOX", 1, "root@example.com", nil, base),
		envelopeEmail("INBOX", 2, "reply1@example.com", []string{"root@example.com"}, base.Add(time.Hour)),
		envelopeEmail("INBOX", 3, "reply2@example.com", []string{"reply1@example.com"}, base.Add(2*time.Hour)),
		envelopeEmail("INBOX", 4, "unrelated@example.com", nil, base.Add(3*time.Hour)),
	}
	g := buildThreadGraph(emails)

	t1 := threadIDFor(g, "root@example.com", "")
	t2 := threadIDFor(g, "reply1@example.com", "")
	t3 := threadIDFor(g, "reply2@example.com", "")
	t4 := threadIDFor(g, "unrelated@example.com", "")

	if t1 != t2 || t2 != t3 {
		t.Fatalf("expected root/reply1/reply2 in the same thread, got %q %q %q", t1, t2, t3)
	}
	if t4 == t1 {
		t.Fatal("unrelated message should not share a thread with the reply chain")
	}
}

func TestThreadEmailIDsSortedByReceivedAt(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	emails := []imapsync.Email{
		envelopeEmail("INBOX", 2, "reply@example.com", []string{"root@example.com"}, base.Add(time.Hour)),
		envelopeEmail("INBOX", 1, "root@example.com", nil, base),
	}
	g := buildThreadGraph(emails)
	threadID := threadIDFor(g, "root@example.com", "")

	ids := threadEmailIDs(g, emails, threadID)
	if len(ids) != 2 {
		t.Fatalf("expected 2 emails in thread, got %d", len(ids))
	}
	if ids[0] != encodeEmailID("INBOX", 1) || ids[1] != encodeEmailID("INBOX", 2) {
		t.Fatalf("expected root (uid 1) before reply (uid 2), got %v", ids)
	}
}

func TestThreadIDForMissingMessageIDIsSingleton(t *testing.T) {
	g := newThreadGraph()
	id1 := threadIDFor(g, "", "email-a")
	id2 := threadIDFor(g, "", "email-b")
	if id1 == id2 {
		t.Fatal("messages with no Message-ID should not be merged into the same thread")
	}
}
