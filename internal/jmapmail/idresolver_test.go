package jmapmail

import "testing"

func TestIDResolverMailboxIDRoundTrip(t *testing.T) {
	r := testResolver(t)
	id := r.mailboxID("INBOX")
	name, ok := r.mailboxName(id)
	if !ok || name != "INBOX" {
		t.Fatalf("got name=%q ok=%v, want INBOX/true", name, ok)
	}
}

func TestIDResolverMailboxNameUnknownID(t *testing.T) {
	r := testResolver(t)
	_, ok := r.mailboxName("never-minted")
	if ok {
		t.Fatal("expected ok=false for an id this resolver never minted")
	}
}

func TestIDResolverMailboxIDStableAcrossCalls(t *testing.T) {
	r := testResolver(t)
	id1 := r.mailboxID("Sent")
	id2 := r.mailboxID("Sent")
	if id1 != id2 {
		t.Fatalf("expected stable id across calls, got %q and %q", id1, id2)
	}
}
