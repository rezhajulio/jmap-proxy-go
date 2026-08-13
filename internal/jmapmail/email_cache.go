package jmapmail

import (
	"context"
	"fmt"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

// loadAllEmailsWithConnCached is loadAllEmailsWithConn's CONDSTORE-aware
// sibling: per mailbox, it consults internal/store's mailbox_sync cache
// and only asks IMAP for what actually changed (see
// internal/imapsync/condstore.go), instead of re-fetching every message's
// envelope on every call. Falls back to a full per-mailbox fetch on first
// sync, a UIDVALIDITY change (the mailbox was recreated), or when the
// server doesn't support CONDSTORE.
func loadAllEmailsWithConnCached(conn *imapsync.Conn, s *store.Store, account string, withBodyStructure bool) ([]imapsync.Email, map[string]imapsync.Mailbox, error) {
	mailboxes, err := conn.ListMailboxes()
	if err != nil {
		return nil, nil, fmt.Errorf("list mailboxes: %w", err)
	}
	byName := make(map[string]imapsync.Mailbox, len(mailboxes))
	for _, mb := range mailboxes {
		byName[mb.Name] = mb
	}

	var all []imapsync.Email
	for _, mb := range mailboxes {
		emails, err := syncMailboxCached(conn, s, account, mb, withBodyStructure)
		if err != nil {
			return nil, nil, fmt.Errorf("sync %q: %w", mb.Name, err)
		}
		all = append(all, emails...)
	}
	return all, byName, nil
}

func syncMailboxCached(conn *imapsync.Conn, s *store.Store, account string, mb imapsync.Mailbox, withBodyStructure bool) ([]imapsync.Email, error) {
	ctx := context.Background()
	cached, err := s.GetMailboxSync(ctx, account, mb.Name)
	if err != nil && err != store.ErrNotFound {
		return nil, err
	}
	stale := err == store.ErrNotFound || cached.UIDValidity != mb.UIDValidity

	if !stale && cached.HighestModSeq == mb.HighestModSeq {
		return cachedToIMAPEmails(mb.Name, cached.Emails), nil
	}

	if !stale {
		changed, currentUIDs, ferr := conn.FetchChangedSince(mb.Name, cached.HighestModSeq)
		if ferr == nil {
			merged := mergeMailboxCache(cached.Emails, changed, currentUIDs)
			if perr := s.PutMailboxSync(ctx, account, mb.Name, store.MailboxSync{
				UIDValidity:   mb.UIDValidity,
				HighestModSeq: mb.HighestModSeq,
				Emails:        merged,
			}); perr != nil {
				return nil, perr
			}
			return cachedToIMAPEmails(mb.Name, merged), nil
		}
		if ferr != imapsync.ErrCondStoreUnsupported {
			return nil, ferr
		}
		// CONDSTORE unsupported - fall through to a full fetch.
	}

	uids, err := conn.SearchUIDs(mb.Name, &imap.SearchCriteria{})
	if err != nil {
		return nil, err
	}
	emails, err := conn.FetchEnvelopes(mb.Name, uids, withBodyStructure)
	if err != nil {
		return nil, err
	}
	if !withBodyStructure {
		// A caller that doesn't need BODYSTRUCTURE-derived HasAttachment
		// must not be the one to (re)populate the persistent cache here:
		// every message would be written with HasAttachment=false,
		// silently breaking Email/query's hasAttachment filter for
		// whoever reads the cache next. Leave the cache stale/absent so
		// the next caller that actually needs attachment info still
		// triggers a full, correct rebuild.
		return emails, nil
	}
	cachedEmails := make([]store.CachedEmail, len(emails))
	for i, e := range emails {
		cachedEmails[i] = cachedEmailFromIMAP(e)
	}
	if perr := s.PutMailboxSync(ctx, account, mb.Name, store.MailboxSync{
		UIDValidity:   mb.UIDValidity,
		HighestModSeq: mb.HighestModSeq,
		Emails:        cachedEmails,
	}); perr != nil {
		return nil, perr
	}
	return emails, nil
}

// mergeMailboxCache applies a CONDSTORE CHANGEDSINCE result onto a prior
// snapshot: drop anything no longer in currentUIDs (expunged), then
// upsert every changed/new message.
func mergeMailboxCache(prior []store.CachedEmail, changed []imapsync.Email, currentUIDs map[uint32]bool) []store.CachedEmail {
	byUID := make(map[uint32]store.CachedEmail, len(prior))
	for _, ce := range prior {
		if currentUIDs[ce.UID] {
			byUID[ce.UID] = ce
		}
	}
	for _, e := range changed {
		byUID[e.UID] = cachedEmailFromIMAP(e)
	}
	out := make([]store.CachedEmail, 0, len(byUID))
	for _, ce := range byUID {
		out = append(out, ce)
	}
	return out
}

func cachedToIMAPEmails(mailboxName string, cached []store.CachedEmail) []imapsync.Email {
	out := make([]imapsync.Email, len(cached))
	for i, ce := range cached {
		out[i] = imapEmailFromCached(mailboxName, ce)
	}
	return out
}

func cachedEmailFromIMAP(e imapsync.Email) store.CachedEmail {
	ce := store.CachedEmail{
		UID:           e.UID,
		Flags:         flagsToStrings(e.Flags),
		InternalDate:  e.InternalDate,
		Size:          e.Size,
		HasAttachment: e.HasAttachment,
	}
	if env := e.Envelope; env != nil {
		ce.Subject = env.Subject
		ce.MessageID = env.MessageID
		ce.InReplyTo = env.InReplyTo
		ce.SentAt = env.Date
		ce.From = addressesToCached(env.From)
		ce.To = addressesToCached(env.To)
		ce.CC = addressesToCached(env.Cc)
		ce.BCC = addressesToCached(env.Bcc)
		ce.ReplyTo = addressesToCached(env.ReplyTo)
	}
	return ce
}

func imapEmailFromCached(mailboxName string, ce store.CachedEmail) imapsync.Email {
	return imapsync.Email{
		MailboxName:  mailboxName,
		UID:          ce.UID,
		Flags:        stringsToFlags(ce.Flags),
		InternalDate: ce.InternalDate,
		Size:         ce.Size,
		Envelope: &imap.Envelope{
			Date:      ce.SentAt,
			Subject:   ce.Subject,
			From:      addressesFromCached(ce.From),
			ReplyTo:   addressesFromCached(ce.ReplyTo),
			To:        addressesFromCached(ce.To),
			Cc:        addressesFromCached(ce.CC),
			Bcc:       addressesFromCached(ce.BCC),
			InReplyTo: ce.InReplyTo,
			MessageID: ce.MessageID,
		},
		HasAttachment: ce.HasAttachment,
	}
}

func flagsToStrings(flags []imap.Flag) []string {
	out := make([]string, len(flags))
	for i, f := range flags {
		out[i] = string(f)
	}
	return out
}

func stringsToFlags(flags []string) []imap.Flag {
	out := make([]imap.Flag, len(flags))
	for i, f := range flags {
		out[i] = imap.Flag(f)
	}
	return out
}

func addressesToCached(addrs []imap.Address) []store.CachedAddress {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]store.CachedAddress, len(addrs))
	for i, a := range addrs {
		out[i] = store.CachedAddress{Name: a.Name, Mailbox: a.Mailbox, Host: a.Host}
	}
	return out
}

func addressesFromCached(addrs []store.CachedAddress) []imap.Address {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]imap.Address, len(addrs))
	for i, a := range addrs {
		out[i] = imap.Address{Name: a.Name, Mailbox: a.Mailbox, Host: a.Host}
	}
	return out
}
