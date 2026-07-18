package jmapmail

import (
	"testing"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

func TestFromIMAPMailboxTopLevel(t *testing.T) {
	r := testResolver(t)
	inbox := imapsync.Mailbox{Name: "INBOX", Delim: '/', TotalEmails: 5, UnreadEmails: 2}
	byName := map[string]imapsync.Mailbox{"INBOX": inbox}
	jm := fromIMAPMailbox(r, inbox, byName)

	if jm.ID == "" {
		t.Fatal("expected a non-empty id")
	}
	if jm.Name != "INBOX" {
		t.Fatalf("unexpected name: %s", jm.Name)
	}
	if jm.ParentID != nil {
		t.Fatalf("top-level mailbox should have nil parentId, got %v", *jm.ParentID)
	}
	if jm.TotalEmails != 5 || jm.UnreadEmails != 2 {
		t.Fatalf("counts not carried through: %+v", jm)
	}
}

func TestFromIMAPMailboxIDStableAcrossCalls(t *testing.T) {
	r := testResolver(t)
	inbox := imapsync.Mailbox{Name: "INBOX"}
	byName := map[string]imapsync.Mailbox{"INBOX": inbox}

	id1 := fromIMAPMailbox(r, inbox, byName).ID
	id2 := fromIMAPMailbox(r, inbox, byName).ID
	if id1 != id2 {
		t.Fatalf("expected the same mailbox to get the same id across calls, got %q and %q", id1, id2)
	}
}

func TestFromIMAPMailboxParentResolution(t *testing.T) {
	r := testResolver(t)
	parent := imapsync.Mailbox{Name: "Projects", Delim: '/'}
	child := imapsync.Mailbox{Name: "Projects/2026", Delim: '/', ParentName: "Projects"}
	byName := map[string]imapsync.Mailbox{"Projects": parent, "Projects/2026": child}

	parentID := fromIMAPMailbox(r, parent, byName).ID
	jm := fromIMAPMailbox(r, child, byName)
	if jm.ParentID == nil || *jm.ParentID != parentID {
		t.Fatalf("expected parentId to resolve to Projects' id (%q), got %v", parentID, jm.ParentID)
	}
	if jm.Name != "2026" {
		t.Fatalf("expected leaf display name, got %q", jm.Name)
	}
}

func TestFromIMAPMailboxInboxRights(t *testing.T) {
	r := testResolver(t)
	inbox := imapsync.Mailbox{Name: "INBOX", Role: "inbox"}
	jm := fromIMAPMailbox(r, inbox, map[string]imapsync.Mailbox{"INBOX": inbox})
	if jm.MyRights.MayDelete || jm.MyRights.MayRename {
		t.Fatalf("INBOX should not be renamable/deletable: %+v", jm.MyRights)
	}
}

func TestFromIMAPMailboxRoleOmittedWhenEmpty(t *testing.T) {
	r := testResolver(t)
	mb := imapsync.Mailbox{Name: "Projects"}
	jm := fromIMAPMailbox(r, mb, map[string]imapsync.Mailbox{"Projects": mb})
	if jm.Role != nil {
		t.Fatalf("expected nil role, got %v", *jm.Role)
	}
}

func TestMailboxSetStateStable(t *testing.T) {
	mbs := []imapsync.Mailbox{
		{Name: "INBOX", UIDValidity: 1, TotalEmails: 5},
		{Name: "Sent", UIDValidity: 2, TotalEmails: 3},
	}
	s1 := mailboxSetState(mbs)
	s2 := mailboxSetState([]imapsync.Mailbox{mbs[1], mbs[0]}) // reordered
	if s1 != s2 {
		t.Fatalf("state should not depend on input order: %s vs %s", s1, s2)
	}
}

func TestMailboxSetStateChangesWithCounts(t *testing.T) {
	base := []imapsync.Mailbox{{Name: "INBOX", UIDValidity: 1, TotalEmails: 5}}
	changed := []imapsync.Mailbox{{Name: "INBOX", UIDValidity: 1, TotalEmails: 6}}
	if mailboxSetState(base) == mailboxSetState(changed) {
		t.Fatal("state should change when message counts change")
	}
}

func TestEncodeDecodeIDRoundTrip(t *testing.T) {
	name := "Projects/2026 Q1"
	id := encodeID(name)
	got, err := decodeID(id)
	if err != nil {
		t.Fatal(err)
	}
	if got != name {
		t.Fatalf("got %q, want %q", got, name)
	}
}
