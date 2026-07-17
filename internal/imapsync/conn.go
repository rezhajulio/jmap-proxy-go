// Package imapsync translates between JMAP Mail semantics and an IMAP+SMTP
// backend via github.com/emersion/go-imap/v2, the risk area called out in
// README.md (this is where jmap-perl bug #63 - a broken XLIST fallback -
// lived; go-imap avoids that class of bug by using LIST+SPECIAL-USE
// (RFC 6154) rather than the deprecated Gmail-specific XLIST extension).
package imapsync

import (
	"crypto/tls"
	"fmt"

	"github.com/emersion/go-imap/v2/imapclient"
)

// Security is the transport security mode for an IMAP or SMTP connection,
// matching the values stored in internal/store.Account.
type Security string

const (
	SecuritySSL      Security = "ssl"
	SecurityStartTLS Security = "starttls"
	SecurityNone     Security = "none"
)

// Conn wraps an authenticated IMAP connection for one account.
type Conn struct {
	client *imapclient.Client
}

// Connect dials, negotiates TLS per security, and logs in.
func Connect(host string, port int, security Security, username, password string) (*Conn, error) {
	addr := fmt.Sprintf("%s:%d", host, port)

	var client *imapclient.Client
	var err error
	switch security {
	case SecuritySSL:
		client, err = imapclient.DialTLS(addr, nil)
	case SecurityStartTLS:
		client, err = imapclient.DialStartTLS(addr, &imapclient.Options{TLSConfig: &tls.Config{ServerName: host}})
	case SecurityNone:
		client, err = imapclient.DialInsecure(addr, nil)
	default:
		return nil, fmt.Errorf("unknown IMAP security mode %q", security)
	}
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}

	if err := client.Login(username, password).Wait(); err != nil {
		client.Close()
		return nil, fmt.Errorf("login: %w", err)
	}

	return &Conn{client: client}, nil
}

func (c *Conn) Close() error {
	c.client.Logout().Wait()
	return c.client.Close()
}
