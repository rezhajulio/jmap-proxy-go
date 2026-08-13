package jmapmail

import (
	"fmt"
	"sort"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

// resolveMailboxIDs decodes and validates a JMAP mailboxIds set (only the
// true-valued entries), returning the underlying IMAP mailbox names in a
// deterministic (sorted) order.
func resolveMailboxIDs(r *idResolver, byName map[string]imapsync.Mailbox, mailboxIDs map[string]bool) ([]string, *SetError) {
	var names []string
	for id, want := range mailboxIDs {
		if !want {
			continue
		}
		name, ok := r.mailboxName(id)
		if !ok {
			e := setError("notFound", "mailboxId "+id+" does not reference an existing mailbox")
			return nil, &e
		}
		if _, ok := byName[name]; !ok {
			e := setError("notFound", "mailboxId "+id+" does not reference an existing mailbox")
			return nil, &e
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		e := invalidProperties("mailboxIds must contain at least one mailbox", "mailboxIds")
		return nil, &e
	}
	sort.Strings(names)
	return names, nil
}

// appendAndFetch IMAP-APPENDs content to mailboxNames[0] (the primary
// copy this Email's id will identify), best-effort COPYs it into any
// additional mailboxNames, and re-fetches the primary copy's envelope.
//
// Additional mailboxIds beyond the primary produce distinct physical
// messages with their own ids under this implementation's per-copy Email
// model (see the internal/jmapmail package doc) - they aren't reachable
// via the id this call returns.
func appendAndFetch(conn *imapsync.Conn, mailboxNames []string, content []byte, flags []imap.Flag, receivedAt time.Time) (imapsync.Email, *SetError) {
	primary := mailboxNames[0]
	uid, err := conn.AppendMessage(primary, content, flags, receivedAt)
	if err != nil {
		e := setError("serverFail", fmt.Sprintf("append to %q: %v", primary, err))
		return imapsync.Email{}, &e
	}
	if uid == 0 {
		e := setError("serverFail", "IMAP server did not report the new message's UID (no UIDPLUS/IMAP4rev2 support)")
		return imapsync.Email{}, &e
	}

	for _, extra := range mailboxNames[1:] {
		_, _ = conn.CopyMessage(primary, uid, extra)
	}

	fetched, err := conn.FetchEnvelopes(primary, []uint32{uid}, true)
	if err != nil || len(fetched) == 0 {
		e := setError("serverFail", "appended but failed to re-fetch the new message")
		return imapsync.Email{}, &e
	}
	return fetched[0], nil
}

// emailWithThreadID converts msg into its JMAP representation, computing
// threadId from allEmails (which must already include msg).
func emailWithThreadID(r *idResolver, allEmails []imapsync.Email, msg imapsync.Email, text *imapsync.TextParts) Email {
	graph := buildThreadGraph(allEmails)
	messageID := ""
	if msg.Envelope != nil {
		messageID = msg.Envelope.MessageID
	}
	id := encodeEmailID(msg.MailboxName, msg.UID)
	return fromIMAPEmail(r, msg, threadIDFor(graph, messageID, id), text)
}
