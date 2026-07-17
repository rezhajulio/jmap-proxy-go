// Package jmapmail implements the JMAP Mail (RFC 8621) methods -
// Mailbox/Email/Thread/EmailSubmission - backed by internal/imapsync. There
// is no separate opaque-id namespace in a bare IMAP backend, so JMAP ids are
// derived deterministically from IMAP identifiers themselves (mailbox name,
// UID) rather than minted and stored.
package jmapmail

import "encoding/base64"

// encodeID turns an arbitrary string (an IMAP mailbox name, or
// "mailboxName\x00uid" for an email) into a JMAP Id: RFC 8620 §1.2
// restricts Id to [A-Za-z0-9_-]{1,255}, which is exactly the
// base64.RawURLEncoding alphabet.
func encodeID(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func decodeID(id string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
