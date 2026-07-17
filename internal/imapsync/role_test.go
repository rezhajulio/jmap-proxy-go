package imapsync

import (
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestInferRoleInbox(t *testing.T) {
	if role := InferRole("INBOX", nil); role != "inbox" {
		t.Fatalf("got %q, want inbox", role)
	}
	if role := InferRole("inbox", nil); role != "inbox" {
		t.Fatalf("case-insensitive INBOX match failed, got %q", role)
	}
}

func TestInferRoleSpecialUse(t *testing.T) {
	cases := []struct {
		attr imap.MailboxAttr
		want string
	}{
		{imap.MailboxAttrArchive, "archive"},
		{imap.MailboxAttrDrafts, "drafts"},
		{imap.MailboxAttrJunk, "junk"},
		{imap.MailboxAttrSent, "sent"},
		{imap.MailboxAttrTrash, "trash"},
	}
	for _, c := range cases {
		got := InferRole("Some Random Name", []imap.MailboxAttr{c.attr})
		if got != c.want {
			t.Errorf("attr %v: got role %q, want %q", c.attr, got, c.want)
		}
	}
}

func TestInferRoleSpecialUseWinsOverName(t *testing.T) {
	// A folder literally named "Trash" but tagged \Archive by the server
	// should be treated as archive - SPECIAL-USE is authoritative.
	got := InferRole("Trash", []imap.MailboxAttr{imap.MailboxAttrArchive})
	if got != "archive" {
		t.Fatalf("got %q, want archive (SPECIAL-USE should win over name)", got)
	}
}

func TestInferRoleNameFallback(t *testing.T) {
	cases := map[string]string{
		"Sent":          "sent",
		"Sent Items":    "sent",
		"Drafts":        "drafts",
		"Trash":         "trash",
		"Deleted Items": "trash",
		"Junk":          "junk",
		"Junk E-mail":   "junk",
		"Spam":          "junk",
		"Archive":       "archive",
	}
	for name, want := range cases {
		got := InferRole(name, nil)
		if got != want {
			t.Errorf("name %q: got role %q, want %q", name, got, want)
		}
	}
}

func TestInferRoleUnknownFolder(t *testing.T) {
	if role := InferRole("Projects/2026", nil); role != "" {
		t.Fatalf("got %q, want empty role for an arbitrary folder", role)
	}
}

func TestParentName(t *testing.T) {
	cases := []struct {
		name  string
		delim rune
		want  string
	}{
		{"Projects/2026", '/', "Projects"},
		{"INBOX", '/', ""},
		{"Top", 0, ""},
	}
	for _, c := range cases {
		if got := parentName(c.name, c.delim); got != c.want {
			t.Errorf("parentName(%q, %q) = %q, want %q", c.name, c.delim, got, c.want)
		}
	}
}

func TestLeafName(t *testing.T) {
	if got := leafName("Projects/2026", '/'); got != "2026" {
		t.Fatalf("got %q, want 2026", got)
	}
	if got := leafName("INBOX", '/'); got != "INBOX" {
		t.Fatalf("got %q, want INBOX", got)
	}
}
