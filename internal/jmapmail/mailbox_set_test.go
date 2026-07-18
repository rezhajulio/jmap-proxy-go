package jmapmail

import (
	"testing"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

func TestMailboxDelimiterPicksFirstNonZero(t *testing.T) {
	mbs := []imapsync.Mailbox{{Name: "INBOX", Delim: 0}, {Name: "Projects/2026", Delim: '/'}}
	if got := mailboxDelimiter(mbs); got != '/' {
		t.Fatalf("got %q, want '/'", got)
	}
}

func TestMailboxDelimiterDefaultsToSlash(t *testing.T) {
	if got := mailboxDelimiter(nil); got != '/' {
		t.Fatalf("got %q, want default '/'", got)
	}
}

func TestLookupMailboxByID(t *testing.T) {
	r := testResolver(t)
	mb := imapsync.Mailbox{Name: "Archive"}
	byName := map[string]imapsync.Mailbox{"Archive": mb}
	archiveID := r.mailboxID("Archive")

	got, ok := lookupMailboxByID(r, byName, archiveID)
	if !ok || got.Name != "Archive" {
		t.Fatalf("expected to find Archive, got %+v ok=%v", got, ok)
	}

	_, ok = lookupMailboxByID(r, byName, r.mailboxID("NoSuchMailbox"))
	if ok {
		t.Fatal("expected not found for a mailbox id not present in byName")
	}

	_, ok = lookupMailboxByID(r, byName, "unminted-id")
	if ok {
		t.Fatal("expected not found for an id never minted by this resolver")
	}
}
