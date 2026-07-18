package imapsync

import "github.com/emersion/go-imap/v2"

// CreateMailbox issues IMAP CREATE, optionally with SPECIAL-USE attributes
// (RFC 6154) when the server advertises CREATE-SPECIAL-USE. specialUse is
// silently ignored otherwise - the mailbox is still created, just without
// the role hint, which InferRole's name-fallback may or may not recover.
func (c *Conn) CreateMailbox(name string, specialUse []imap.MailboxAttr) error {
	var opts *imap.CreateOptions
	if len(specialUse) > 0 && c.client.Caps().Has(imap.CapCreateSpecialUse) {
		opts = &imap.CreateOptions{SpecialUse: specialUse}
	}
	return c.client.Create(name, opts).Wait()
}

// RenameMailbox issues IMAP RENAME, which handles both a leaf-name change
// and a re-parent (the new full path encodes both).
func (c *Conn) RenameMailbox(oldName, newName string) error {
	return c.client.Rename(oldName, newName, nil).Wait()
}

// DeleteMailbox issues IMAP DELETE. Callers are responsible for the
// mailboxHasChild/mailboxHasEmail RFC 8621 §2.4 checks before calling this -
// IMAP DELETE unconditionally removes the mailbox and its messages.
func (c *Conn) DeleteMailbox(name string) error {
	return c.client.Delete(name).Wait()
}

// SetSubscribed issues IMAP SUBSCRIBE or UNSUBSCRIBE.
func (c *Conn) SetSubscribed(name string, subscribed bool) error {
	if subscribed {
		return c.client.Subscribe(name).Wait()
	}
	return c.client.Unsubscribe(name).Wait()
}
