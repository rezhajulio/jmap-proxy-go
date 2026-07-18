package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// MailboxID returns the stable JMAP id for an IMAP mailbox name, minting
// one on first sight. IMAP identifies mailboxes by name, which can change
// (RENAME) - JMAP ids are immutable (RFC 8620 §1.2) - so the id can't be
// derived from the name directly; it has to be looked up/persisted here
// instead, and carried forward across renames by RenameMailboxID.
func (s *Store) MailboxID(ctx context.Context, account, name string) (string, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id FROM mailbox_ids WHERE account = ? AND name = ?`, account, name)
	var id string
	err := row.Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	id, err = randomID()
	if err != nil {
		return "", err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO mailbox_ids (account, id, name) VALUES (?, ?, ?)`, account, id, name)
	if err != nil {
		return "", err
	}
	return id, nil
}

// RenameMailboxID updates the name a previously-minted mailbox id points
// to, preserving id stability across an IMAP RENAME. A no-op if oldName
// was never looked up before (nothing to preserve yet).
func (s *Store) RenameMailboxID(ctx context.Context, account, oldName, newName string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mailbox_ids SET name = ? WHERE account = ? AND name = ?`, newName, account, oldName)
	return err
}

// MailboxNameByID reverses MailboxID.
func (s *Store) MailboxNameByID(ctx context.Context, account, id string) (name string, found bool, err error) {
	row := s.db.QueryRowContext(ctx, `SELECT name FROM mailbox_ids WHERE account = ? AND id = ?`, account, id)
	err = row.Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return name, true, nil
}
