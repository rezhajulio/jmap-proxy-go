package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// CachedAddress mirrors the address fields jmapmail needs, independent of
// any IMAP library type (see internal/store's layering: this package
// doesn't import IMAP-specific packages).
type CachedAddress struct {
	Name    string `json:"name,omitempty"`
	Mailbox string `json:"mailbox"`
	Host    string `json:"host"`
}

// CachedEmail is one mailbox_sync snapshot entry: enough of a message's
// envelope metadata to serve Email/query filtering+sorting and thread
// grouping without re-fetching it from IMAP, until it or a sibling message
// changes (see MailboxSync's doc comment).
type CachedEmail struct {
	UID           uint32          `json:"uid"`
	Flags         []string        `json:"flags"`
	InternalDate  time.Time       `json:"internalDate"`
	Size          uint32          `json:"size"`
	Subject       string          `json:"subject,omitempty"`
	MessageID     string          `json:"messageId,omitempty"`
	InReplyTo     []string        `json:"inReplyTo,omitempty"`
	SentAt        time.Time       `json:"sentAt"`
	From          []CachedAddress `json:"from,omitempty"`
	To            []CachedAddress `json:"to,omitempty"`
	CC            []CachedAddress `json:"cc,omitempty"`
	BCC           []CachedAddress `json:"bcc,omitempty"`
	ReplyTo       []CachedAddress `json:"replyTo,omitempty"`
	HasAttachment bool            `json:"hasAttachment"`
}

// MailboxSync is one mailbox's cached CONDSTORE sync point (see
// internal/imapsync/condstore.go): the UIDVALIDITY and HIGHESTMODSEQ this
// snapshot is valid as of, and the message metadata as of that point.
// Invalidated wholesale (not incrementally repaired) if UIDVALIDITY ever
// changes underneath it.
type MailboxSync struct {
	UIDValidity   uint32
	HighestModSeq uint64
	Emails        []CachedEmail
}

func (s *Store) GetMailboxSync(ctx context.Context, account, mailboxName string) (*MailboxSync, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT uidvalidity, highestmodseq, emails FROM mailbox_sync WHERE account = ? AND mailbox_name = ?`, account, mailboxName)
	var sync MailboxSync
	var emailsJSON string
	err := row.Scan(&sync.UIDValidity, &sync.HighestModSeq, &emailsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(emailsJSON), &sync.Emails); err != nil {
		return nil, err
	}
	return &sync, nil
}

func (s *Store) PutMailboxSync(ctx context.Context, account, mailboxName string, sync MailboxSync) error {
	emailsJSON, err := json.Marshal(sync.Emails)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO mailbox_sync (account, mailbox_name, uidvalidity, highestmodseq, emails)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(account, mailbox_name) DO UPDATE SET
	uidvalidity = excluded.uidvalidity,
	highestmodseq = excluded.highestmodseq,
	emails = excluded.emails`,
		account, mailboxName, sync.UIDValidity, sync.HighestModSeq, string(emailsJSON))
	return err
}
