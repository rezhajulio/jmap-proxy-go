package jmapmail

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

// Mailbox is the RFC 8621 §2 Mailbox object.
type Mailbox struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ParentID      *string  `json:"parentId"`
	Role          *string  `json:"role"`
	SortOrder     int      `json:"sortOrder"`
	TotalEmails   uint32   `json:"totalEmails"`
	UnreadEmails  uint32   `json:"unreadEmails"`
	TotalThreads  uint32   `json:"totalThreads"`
	UnreadThreads uint32   `json:"unreadThreads"`
	MyRights      MyRights `json:"myRights"`
	IsSubscribed  bool     `json:"isSubscribed"`
}

// MyRights is the RFC 8621 §2 Mailbox "myRights" object.
type MyRights struct {
	MayReadItems   bool `json:"mayReadItems"`
	MayAddItems    bool `json:"mayAddItems"`
	MayRemoveItems bool `json:"mayRemoveItems"`
	MaySetSeen     bool `json:"maySetSeen"`
	MaySetKeywords bool `json:"maySetKeywords"`
	MayCreateChild bool `json:"mayCreateChild"`
	MayRename      bool `json:"mayRename"`
	MayDelete      bool `json:"mayDelete"`
	MaySubmit      bool `json:"maySubmit"`
}

// fromIMAPMailbox converts one synced IMAP mailbox into its JMAP
// representation. byName is the full set of mailboxes in the account,
// needed to resolve a parent name into a parent id.
func fromIMAPMailbox(r *idResolver, mb imapsync.Mailbox, byName map[string]imapsync.Mailbox) Mailbox {
	out := Mailbox{
		ID:           r.mailboxID(mb.Name),
		Name:         leafDisplayName(mb),
		SortOrder:    mb.SortOrder,
		TotalEmails:  mb.TotalEmails,
		UnreadEmails: mb.UnreadEmails,
		// TODO(M1 follow-up): real distinct-thread counts require scanning
		// References/In-Reply-To across the mailbox; approximate with
		// message counts until Thread/get's grouping is cached.
		TotalThreads:  mb.TotalEmails,
		UnreadThreads: mb.UnreadEmails,
		IsSubscribed:  mb.Subscribed,
		MyRights: MyRights{
			MayReadItems:   true,
			MayAddItems:    true,
			MayRemoveItems: true,
			MaySetSeen:     true,
			MaySetKeywords: true,
			MayCreateChild: true,
			MayRename:      mb.Role != "inbox",
			MayDelete:      mb.Role != "inbox",
			MaySubmit:      true,
		},
	}
	if mb.Role != "" {
		role := mb.Role
		out.Role = &role
	}
	if mb.ParentName != "" {
		if _, ok := byName[mb.ParentName]; ok {
			id := r.mailboxID(mb.ParentName)
			out.ParentID = &id
		}
	}
	return out
}

func leafDisplayName(mb imapsync.Mailbox) string {
	if mb.Delim == 0 {
		return mb.Name
	}
	name := mb.Name
	for i := len(name) - 1; i >= 0; i-- {
		if rune(name[i]) == mb.Delim {
			return name[i+1:]
		}
	}
	return name
}

// ComputeState returns the current mailbox-set state token for conn's
// account, for use as a JMAP session/mailbox state (see mailboxSetState).
func ComputeState(conn *imapsync.Conn) (string, error) {
	mailboxes, err := conn.ListMailboxes()
	if err != nil {
		return "", err
	}
	return mailboxSetState(mailboxes), nil
}

// mailboxSetState is a deterministic hash of the current mailbox set, used
// as both Mailbox/get's "state" and Mailbox/changes' comparison point.
// There is no persistent change log yet (see internal/store doc comment),
// so Mailbox/changes can only serve the no-op case (sinceState == current)
// and must return cannotCalculateChanges otherwise.
func mailboxSetState(mailboxes []imapsync.Mailbox) string {
	names := make([]string, len(mailboxes))
	byName := make(map[string]imapsync.Mailbox, len(mailboxes))
	for i, mb := range mailboxes {
		names[i] = mb.Name
		byName[mb.Name] = mb
	}
	sort.Strings(names)

	h := sha256.New()
	for _, name := range names {
		mb := byName[name]
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00%d\x00%d\x00", mb.Name, mb.UIDValidity, mb.HighestModSeq, mb.TotalEmails, mb.UnreadEmails)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
