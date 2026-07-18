package jmapmail

import (
	"errors"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

// connKey, storeKey, and senderKey are the jmapserver.CallContext.Values
// keys under which Server.PrepareContext (see cmd/jmap-proxy-go) stashes
// the request's IMAP connection, change-log store, and SMTP sender.
const (
	connKey   = "imapConn"
	storeKey  = "store"
	senderKey = "emailSender"
)

// WithConn returns a jmapserver.CallContext.Values entry for conn. Callers
// wire this up in their Server.PrepareContext implementation.
func WithConn(values map[string]any, conn *imapsync.Conn) {
	values[connKey] = conn
}

// WithStore attaches the change-log/blob store. Optional: handlers that
// use it (Foo/changes, blob upload/download) degrade to
// cannotCalculateChanges / an error if it's absent.
func WithStore(values map[string]any, s *store.Store) {
	values[storeKey] = s
}

// WithSender attaches the SMTP sender used by EmailSubmission/set.
func WithSender(values map[string]any, sender EmailSender) {
	values[senderKey] = sender
}

func connFromContext(ctx *jmapserver.CallContext) (*imapsync.Conn, error) {
	conn, ok := ctx.Values[connKey].(*imapsync.Conn)
	if !ok || conn == nil {
		return nil, errors.New("no IMAP connection attached to this request")
	}
	return conn, nil
}

func storeFromContext(ctx *jmapserver.CallContext) (*store.Store, error) {
	s, ok := ctx.Values[storeKey].(*store.Store)
	if !ok || s == nil {
		return nil, errors.New("no store attached to this request")
	}
	return s, nil
}

func senderFromContext(ctx *jmapserver.CallContext) (EmailSender, error) {
	sender, ok := ctx.Values[senderKey].(EmailSender)
	if !ok || sender == nil {
		return nil, errors.New("no email sender attached to this request")
	}
	return sender, nil
}
