package jmapmail

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

func TestFromIMAPEmailBasicFields(t *testing.T) {
	r := testResolver(t)
	msg := imapsync.Email{
		MailboxName:  "INBOX",
		UID:          42,
		Flags:        []imap.Flag{imap.FlagSeen, imap.FlagFlagged},
		InternalDate: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
		Size:         1234,
		Envelope: &imap.Envelope{
			Subject:   "Hello",
			MessageID: "abc@example.com",
			From:      []imap.Address{{Name: "Alice", Mailbox: "alice", Host: "example.com"}},
		},
	}
	jm := fromIMAPEmail(r, msg, "thread1", nil)

	if jm.ID != encodeEmailID("INBOX", 42) {
		t.Fatalf("unexpected id: %s", jm.ID)
	}
	if !jm.MailboxIDs[r.mailboxID("INBOX")] {
		t.Fatalf("expected mailboxIds to include INBOX: %+v", jm.MailboxIDs)
	}
	if !jm.Keywords["$seen"] || !jm.Keywords["$flagged"] {
		t.Fatalf("expected $seen and $flagged keywords, got %+v", jm.Keywords)
	}
	if jm.Subject == nil || *jm.Subject != "Hello" {
		t.Fatalf("unexpected subject: %v", jm.Subject)
	}
	if len(jm.From) != 1 || jm.From[0].Email != "alice@example.com" {
		t.Fatalf("unexpected from: %+v", jm.From)
	}
	if jm.TextBody != nil || jm.BodyValues != nil {
		t.Fatalf("expected no body content when text is nil, got %+v / %+v", jm.TextBody, jm.BodyValues)
	}
}

func TestFromIMAPEmailWithBody(t *testing.T) {
	r := testResolver(t)
	msg := imapsync.Email{MailboxName: "INBOX", UID: 1, Envelope: &imap.Envelope{}}
	text := &imapsync.TextParts{Text: "hello world", HasAttachment: true}
	jm := fromIMAPEmail(r, msg, "thread1", text)

	if !jm.HasAttachment {
		t.Fatal("expected hasAttachment true")
	}
	if len(jm.TextBody) != 1 || jm.TextBody[0].PartID != "text" {
		t.Fatalf("unexpected textBody: %+v", jm.TextBody)
	}
	if jm.BodyValues["text"].Value != "hello world" {
		t.Fatalf("unexpected bodyValues: %+v", jm.BodyValues)
	}
	if jm.Preview != "hello world" {
		t.Fatalf("unexpected preview: %q", jm.Preview)
	}
}

func TestTruncatePreviewCollapsesWhitespaceAndLimitsLength(t *testing.T) {
	long := strings.Repeat("word ", 100)
	preview := truncatePreview(long)
	if len(preview) > previewMaxLen+len("…") {
		t.Fatalf("preview too long: %d chars", len(preview))
	}
	if strings.Contains(preview, "  ") {
		t.Fatal("preview should collapse whitespace")
	}
}

func TestKeywordsFromFlagsCustomFlag(t *testing.T) {
	// RFC 8621 §4.1.3: non-"$" IMAP keywords are lowercased.
	kw := keywordsFromFlags([]imap.Flag{"CustomLabel"})
	if !kw["customlabel"] {
		t.Fatalf("expected custom flag lowercased to a keyword, got %+v", kw)
	}
}

func TestStripHTMLTags(t *testing.T) {
	got := stripHTMLTags(`<div dir="auto">Hello &amp; welcome</div>`)
	if got != " Hello & welcome " {
		t.Fatalf("got %q", got)
	}
}

func TestFromIMAPEmailHTMLOnlyPreviewHasNoMarkup(t *testing.T) {
	r := testResolver(t)
	msg := imapsync.Email{MailboxName: "INBOX", UID: 1, Envelope: &imap.Envelope{}}
	text := &imapsync.TextParts{HTML: `<div dir="auto"></div>`}
	jm := fromIMAPEmail(r, msg, "thread1", text)
	if strings.Contains(jm.Preview, "<") {
		t.Fatalf("preview must not contain raw HTML markup, got %q", jm.Preview)
	}
}

func TestEncodeEmailIDRoundTripsThroughMailboxAndUID(t *testing.T) {
	id1 := encodeEmailID("INBOX", 1)
	id2 := encodeEmailID("INBOX", 2)
	id3 := encodeEmailID("Sent", 1)
	if id1 == id2 || id1 == id3 || id2 == id3 {
		t.Fatalf("expected distinct ids, got %s %s %s", id1, id2, id3)
	}
}
