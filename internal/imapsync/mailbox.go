package imapsync

import (
	"fmt"
	"strings"

	"github.com/emersion/go-imap/v2"
)

// Mailbox is one IMAP folder translated into JMAP Mailbox terms.
type Mailbox struct {
	Name          string // IMAP mailbox name (full path, UTF-8)
	ParentName    string // "" if top-level
	Delim         rune
	Attrs         []imap.MailboxAttr
	Role          string
	SortOrder     int
	UIDValidity   uint32
	HighestModSeq uint64
	TotalEmails   uint32
	UnreadEmails  uint32
	Subscribed    bool
}

func parentName(name string, delim rune) string {
	if delim == 0 {
		return ""
	}
	idx := strings.LastIndexByte(name, byte(delim))
	if idx < 0 {
		return ""
	}
	return name[:idx]
}

func leafName(name string, delim rune) string {
	if delim == 0 {
		return name
	}
	idx := strings.LastIndexByte(name, byte(delim))
	if idx < 0 {
		return name
	}
	return name[idx+1:]
}

// ListMailboxes lists every mailbox in the account with SPECIAL-USE
// attributes and message counts, using LIST's RFC 5819 LIST-STATUS return
// option in a single round trip when the server supports it, falling back
// to one STATUS command per mailbox otherwise.
func (c *Conn) ListMailboxes() ([]Mailbox, error) {
	caps := c.client.Caps()
	statusOpts := &imap.StatusOptions{
		NumMessages: true,
		NumUnseen:   true,
		UIDValidity: true,
	}
	if caps.Has(imap.CapCondStore) {
		statusOpts.HighestModSeq = true
	}

	listOpts := &imap.ListOptions{
		ReturnSubscribed: true,
		ReturnSpecialUse: caps.Has(imap.CapSpecialUse),
	}
	supportsListStatus := caps.Has(imap.CapListStatus) || caps.Has(imap.CapIMAP4rev2)
	if supportsListStatus {
		listOpts.ReturnStatus = statusOpts
	}

	listData, err := c.client.List("", "*", listOpts).Collect()
	if err != nil {
		return nil, fmt.Errorf("LIST: %w", err)
	}

	mailboxes := make([]Mailbox, 0, len(listData))
	for _, d := range listData {
		if hasAttr(d.Attrs, imap.MailboxAttrNoSelect) || hasAttr(d.Attrs, imap.MailboxAttrNonExistent) {
			continue
		}

		mb := Mailbox{
			Name:        d.Mailbox,
			Delim:       d.Delim,
			ParentName:  parentName(d.Mailbox, d.Delim),
			Attrs:       d.Attrs,
			Subscribed:  hasAttr(d.Attrs, imap.MailboxAttrSubscribed),
			UIDValidity: 0,
		}
		mb.Role = InferRole(leafName(d.Mailbox, d.Delim), d.Attrs)
		mb.SortOrder = sortOrderForRole(mb.Role)

		if d.Status != nil {
			applyStatus(&mb, d.Status)
		} else {
			status, err := c.client.Status(d.Mailbox, statusOpts).Wait()
			if err != nil {
				return nil, fmt.Errorf("STATUS %q: %w", d.Mailbox, err)
			}
			applyStatus(&mb, status)
		}

		mailboxes = append(mailboxes, mb)
	}

	return mailboxes, nil
}

func applyStatus(mb *Mailbox, s *imap.StatusData) {
	mb.UIDValidity = s.UIDValidity
	mb.HighestModSeq = s.HighestModSeq
	if s.NumMessages != nil {
		mb.TotalEmails = *s.NumMessages
	}
	if s.NumUnseen != nil {
		mb.UnreadEmails = *s.NumUnseen
	}
}

func hasAttr(attrs []imap.MailboxAttr, target imap.MailboxAttr) bool {
	for _, a := range attrs {
		if a == target {
			return true
		}
	}
	return false
}
