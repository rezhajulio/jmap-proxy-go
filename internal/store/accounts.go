// Package store is the local SQLite cache: account configuration now,
// IMAP sync state and cached JMAP objects as later milestones land.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS accounts (
	email               TEXT PRIMARY KEY,
	login_user          TEXT NOT NULL,
	imap_host           TEXT NOT NULL,
	imap_port           INTEGER NOT NULL,
	imap_security       TEXT NOT NULL,
	smtp_host           TEXT NOT NULL,
	smtp_port           INTEGER NOT NULL,
	smtp_security       TEXT NOT NULL,
	encrypted_password  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS state_transitions (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	account       TEXT NOT NULL,
	entity        TEXT NOT NULL,
	from_state    TEXT NOT NULL,
	to_state      TEXT NOT NULL,
	created_ids   TEXT NOT NULL,
	updated_ids   TEXT NOT NULL,
	destroyed_ids TEXT NOT NULL,
	created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS state_transitions_lookup
	ON state_transitions (account, entity, from_state);
CREATE TABLE IF NOT EXISTS blobs (
	blob_id    TEXT NOT NULL,
	account    TEXT NOT NULL,
	content    BLOB NOT NULL,
	size       INTEGER NOT NULL,
	type       TEXT NOT NULL,
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (account, blob_id)
);
CREATE TABLE IF NOT EXISTS mailbox_ids (
	account TEXT NOT NULL,
	id      TEXT NOT NULL,
	name    TEXT NOT NULL,
	PRIMARY KEY (account, id)
);
CREATE UNIQUE INDEX IF NOT EXISTS mailbox_ids_name ON mailbox_ids (account, name);
CREATE TABLE IF NOT EXISTS submissions (
	account     TEXT NOT NULL,
	id          TEXT NOT NULL,
	email_id    TEXT NOT NULL,
	identity_id TEXT NOT NULL,
	thread_id   TEXT NOT NULL,
	mail_from   TEXT NOT NULL,
	rcpt_to     TEXT NOT NULL,
	send_at     TIMESTAMP NOT NULL,
	undo_status TEXT NOT NULL,
	created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (account, id)
);
CREATE TABLE IF NOT EXISTS mailbox_sync (
	account       TEXT NOT NULL,
	mailbox_name  TEXT NOT NULL,
	uidvalidity   INTEGER NOT NULL,
	highestmodseq INTEGER NOT NULL,
	emails        TEXT NOT NULL,
	updated_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (account, mailbox_name)
);`)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, tokenSchema)
	return err
}

// Account is one row of the accounts table: JMAP identity plus the IMAP/SMTP
// backend it proxies to.
type Account struct {
	Email             string
	LoginUser         string
	IMAPHost          string
	IMAPPort          int
	IMAPSecurity      string
	SMTPHost          string
	SMTPPort          int
	SMTPSecurity      string
	EncryptedPassword string
}

var ErrNotFound = errors.New("account not found")

func (s *Store) GetAccount(ctx context.Context, email string) (*Account, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT email, login_user, imap_host, imap_port, imap_security,
       smtp_host, smtp_port, smtp_security, encrypted_password
FROM accounts WHERE email = ?`, email)

	var a Account
	err := row.Scan(&a.Email, &a.LoginUser, &a.IMAPHost, &a.IMAPPort, &a.IMAPSecurity,
		&a.SMTPHost, &a.SMTPPort, &a.SMTPSecurity, &a.EncryptedPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get account %q: %w", email, err)
	}
	return &a, nil
}

func (s *Store) UpsertAccount(ctx context.Context, a *Account) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO accounts (email, login_user, imap_host, imap_port, imap_security,
                       smtp_host, smtp_port, smtp_security, encrypted_password)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(email) DO UPDATE SET
	login_user = excluded.login_user,
	imap_host = excluded.imap_host,
	imap_port = excluded.imap_port,
	imap_security = excluded.imap_security,
	smtp_host = excluded.smtp_host,
	smtp_port = excluded.smtp_port,
	smtp_security = excluded.smtp_security,
	encrypted_password = excluded.encrypted_password`,
		a.Email, a.LoginUser, a.IMAPHost, a.IMAPPort, a.IMAPSecurity,
		a.SMTPHost, a.SMTPPort, a.SMTPSecurity, a.EncryptedPassword)
	if err != nil {
		return fmt.Errorf("upsert account %q: %w", a.Email, err)
	}
	return nil
}
