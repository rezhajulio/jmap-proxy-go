package imapsync

import (
	"errors"

	"github.com/emersion/go-imap/v2"
)

// ErrCondStoreUnsupported is returned by FetchChangedSince when the server
// doesn't advertise CONDSTORE (RFC 7162) - callers should fall back to a
// full FetchEnvelopes.
var ErrCondStoreUnsupported = errors.New("server does not support CONDSTORE")

// FetchChangedSince fetches metadata only for messages that are new or
// whose flags changed since modseq (RFC 7162 CONDSTORE's CHANGEDSINCE FETCH
// modifier), plus the full current UID set (a cheap UID SEARCH, used by
// callers to detect expunged messages by set difference against a prior
// snapshot).
//
// This is CONDSTORE-based, not QRESYNC-based: real QRESYNC would let the
// server report exactly which UIDs vanished (no need for the full UID
// list), saving a little more, but requires enabling QRESYNC at SELECT
// time in a way go-imap/v2's current client API doesn't cleanly expose.
// The UID SEARCH fallback used here is universally supported by any
// CONDSTORE-capable server and costs one cheap round trip.
func (c *Conn) FetchChangedSince(mailboxName string, modseq uint64) (changed []Email, currentUIDs map[uint32]bool, err error) {
	if !c.client.Caps().Has(imap.CapCondStore) {
		return nil, nil, ErrCondStoreUnsupported
	}
	if err := c.selectReadOnly(mailboxName); err != nil {
		return nil, nil, err
	}

	searchData, err := c.client.UIDSearch(&imap.SearchCriteria{}, nil).Wait()
	if err != nil {
		return nil, nil, err
	}
	currentUIDs = make(map[uint32]bool, len(searchData.AllUIDs()))
	for _, uid := range searchData.AllUIDs() {
		currentUIDs[uint32(uid)] = true
	}

	var all imap.UIDSet
	all.AddRange(1, 0) // "1:*"
	buffers, err := c.client.Fetch(all, &imap.FetchOptions{
		UID:           true,
		Envelope:      true,
		Flags:         true,
		InternalDate:  true,
		RFC822Size:    true,
		BodyStructure: &imap.FetchItemBodyStructure{},
		ChangedSince:  modseq,
	}).Collect()
	if err != nil {
		return nil, nil, err
	}

	changed = make([]Email, len(buffers))
	for i, b := range buffers {
		changed[i] = Email{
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
	return changed, currentUIDs, nil
}
