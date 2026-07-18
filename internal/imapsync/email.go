package imapsync

import (
	"time"

	"github.com/emersion/go-imap/v2"
)

// Email is one IMAP message: cheap-to-fetch metadata (envelope, flags,
// size, body structure) without decoded body content. HasAttachment is
// precomputed from BodyStructure at fetch time so callers (and the
// mailbox_sync cache, which doesn't store BodyStructure - see
// internal/store/email_cache.go) don't need to re-derive it.
type Email struct {
	MailboxName   string
	UID           uint32
	Flags         []imap.Flag
	InternalDate  time.Time
	Size          uint32
	Envelope      *imap.Envelope
	BodyStructure imap.BodyStructure
	HasAttachment bool
}

// selectReadOnly SELECTs (via EXAMINE semantics) a mailbox without side
// effects on message state - Email/get and Email/query must never mark
// messages \Seen as a side effect of reading them; only an explicit
// Email/set keyword patch (M2) may do that.
func (c *Conn) selectReadOnly(mailboxName string) error {
	_, err := c.client.Select(mailboxName, &imap.SelectOptions{ReadOnly: true}).Wait()
	return err
}

// SearchUIDs runs an IMAP SEARCH for criteria within mailboxName.
func (c *Conn) SearchUIDs(mailboxName string, criteria *imap.SearchCriteria) ([]uint32, error) {
	if err := c.selectReadOnly(mailboxName); err != nil {
		return nil, err
	}
	data, err := c.client.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, err
	}
	uids := data.AllUIDs()
	out := make([]uint32, len(uids))
	for i, u := range uids {
		out[i] = uint32(u)
	}
	return out, nil
}

// FetchEnvelopes fetches metadata (no body content) for the given UIDs in
// mailboxName.
func (c *Conn) FetchEnvelopes(mailboxName string, uids []uint32) ([]Email, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	if err := c.selectReadOnly(mailboxName); err != nil {
		return nil, err
	}

	var set imap.UIDSet
	for _, u := range uids {
		set.AddNum(imap.UID(u))
	}

	buffers, err := c.client.Fetch(set, &imap.FetchOptions{
		UID:           true,
		Envelope:      true,
		Flags:         true,
		InternalDate:  true,
		RFC822Size:    true,
		BodyStructure: &imap.FetchItemBodyStructure{},
	}).Collect()
	if err != nil {
		return nil, err
	}

	emails := make([]Email, len(buffers))
	for i, b := range buffers {
		emails[i] = Email{
			MailboxName:   mailboxName,
			UID:           uint32(b.UID),
			Flags:         b.Flags,
			InternalDate:  b.InternalDate,
			Size:          uint32(b.RFC822Size),
			Envelope:      b.Envelope,
			BodyStructure: b.BodyStructure,
			HasAttachment: HasAttachment(b.BodyStructure),
		}
	}
	return emails, nil
}
