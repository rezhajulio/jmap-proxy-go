package jmapmail

import (
	"context"

	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

// idResolver maps between IMAP mailbox names and stable JMAP Mailbox ids
// (see internal/store/mailbox_ids.go's doc comment: ids can't be derived
// from the name directly, since IMAP RENAME changes it but JMAP ids are
// immutable).
type idResolver struct {
	store   *store.Store
	account string
}

func resolverFromContext(ctx *jmapserver.CallContext) (*idResolver, error) {
	s, err := storeFromContext(ctx)
	if err != nil {
		return nil, err
	}
	return &idResolver{store: s, account: ctx.AccountID}, nil
}

// mailboxID returns the stable id for an IMAP mailbox name, minting one on
// first sight. Falls back to the (unstable) name encoding if the store is
// unavailable or errors, so a request still gets a well-formed id rather
// than failing outright.
func (r *idResolver) mailboxID(name string) string {
	id, err := r.store.MailboxID(context.Background(), r.account, name)
	if err != nil {
		return encodeID(name)
	}
	return id
}

// mailboxName reverses mailboxID. ok is false if id is unknown.
func (r *idResolver) mailboxName(id string) (name string, ok bool) {
	name, found, err := r.store.MailboxNameByID(context.Background(), r.account, id)
	if err != nil || !found {
		return "", false
	}
	return name, true
}
