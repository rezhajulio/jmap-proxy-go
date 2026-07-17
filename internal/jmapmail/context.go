package jmapmail

import (
	"errors"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// connKey is the jmapserver.CallContext.Values key under which
// Server.PrepareContext (see cmd/jmap-proxy-go) stashes the request's IMAP
// connection.
const connKey = "imapConn"

// WithConn returns a jmapserver.CallContext.Values entry for conn. Callers
// wire this up in their Server.PrepareContext implementation.
func WithConn(values map[string]any, conn *imapsync.Conn) {
	values[connKey] = conn
}

func connFromContext(ctx *jmapserver.CallContext) (*imapsync.Conn, error) {
	conn, ok := ctx.Values[connKey].(*imapsync.Conn)
	if !ok || conn == nil {
		return nil, errors.New("no IMAP connection attached to this request")
	}
	return conn, nil
}
