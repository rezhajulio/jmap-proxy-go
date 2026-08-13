package jmapmail

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

// ComputeEmailState returns the current Email/Thread state token for
// conn's account, for use outside a jmapserver.CallContext (e.g. the SSE
// endpoint's poll loop).
func ComputeEmailState(conn *imapsync.Conn) (string, error) {
	emails, _, err := loadAllEmailsWithConn(conn, false)
	if err != nil {
		return "", err
	}
	return emailSetState(emails), nil
}

// emailSetState is a deterministic hash of the current account-wide
// message set, used as Email/get's "state", Email/query's "queryState",
// Thread/get's implicit state, and Email/changes' comparison point. See
// mailboxSetState's doc comment for the same no-persistent-history
// caveat.
func emailSetState(emails []imapsync.Email) string {
	type key struct {
		mailbox string
		uid     uint32
	}
	keys := make([]key, len(emails))
	byKey := make(map[key]imapsync.Email, len(emails))
	for i, e := range emails {
		k := key{e.MailboxName, e.UID}
		keys[i] = k
		byKey[k] = e
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].mailbox != keys[j].mailbox {
			return keys[i].mailbox < keys[j].mailbox
		}
		return keys[i].uid < keys[j].uid
	})

	h := sha256.New()
	for _, k := range keys {
		e := byKey[k]
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00%v\x00", e.MailboxName, e.UID, e.Size, e.Flags)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
