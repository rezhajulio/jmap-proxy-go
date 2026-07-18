package imapsync

import (
	"strings"

	"github.com/emersion/go-imap/v2"
)

// specialUseRoles maps RFC 6154 SPECIAL-USE attributes to JMAP Mailbox
// roles (RFC 8621 §2).
var specialUseRoles = map[imap.MailboxAttr]string{
	imap.MailboxAttrAll:       "all",
	imap.MailboxAttrArchive:   "archive",
	imap.MailboxAttrDrafts:    "drafts",
	imap.MailboxAttrFlagged:   "flagged",
	imap.MailboxAttrJunk:      "junk",
	imap.MailboxAttrSent:      "sent",
	imap.MailboxAttrTrash:     "trash",
	imap.MailboxAttrImportant: "important",
}

// nameRoleFallback maps common folder names (lowercased) to JMAP roles,
// used only when the server doesn't advertise SPECIAL-USE for that folder -
// mirroring jmap-perl's behavior against IMAP servers that predate RFC 6154.
var nameRoleFallback = map[string]string{
	"sent":             "sent",
	"sent items":       "sent",
	"sent messages":    "sent",
	"sent mail":        "sent",
	"drafts":           "drafts",
	"draft":            "drafts",
	"trash":            "trash",
	"deleted items":    "trash",
	"deleted messages": "trash",
	"junk":             "junk",
	"junk e-mail":      "junk",
	"spam":             "junk",
	"archive":          "archive",
	"all mail":         "archive",
}

// RoleToSpecialUse reverses specialUseRoles, for Mailbox/set create's
// SPECIAL-USE hint.
func RoleToSpecialUse(role string) (imap.MailboxAttr, bool) {
	for attr, r := range specialUseRoles {
		if r == role {
			return attr, true
		}
	}
	return "", false
}

// InferRole determines a mailbox's JMAP role from its IMAP name and
// SPECIAL-USE attributes. name is the mailbox's own name (not full path,
// though INBOX is always a top-level full path). SPECIAL-USE, when
// advertised, always wins over the name heuristic.
func InferRole(name string, attrs []imap.MailboxAttr) string {
	if strings.EqualFold(name, "INBOX") {
		return "inbox"
	}
	for _, a := range attrs {
		if role, ok := specialUseRoles[a]; ok {
			return role
		}
	}
	if role, ok := nameRoleFallback[strings.ToLower(name)]; ok {
		return role
	}
	return ""
}

// sortOrderForRole gives mailboxes a stable, client-friendly ordering
// (RFC 8621 §2 "sortOrder"), roughly matching jmap-perl's convention.
func sortOrderForRole(role string) int {
	switch role {
	case "inbox":
		return 1
	case "drafts":
		return 10
	case "sent":
		return 20
	case "junk":
		return 30
	case "trash":
		return 40
	case "archive":
		return 50
	default:
		return 1000
	}
}
