package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Submission is one EmailSubmission record (RFC 8621 §7.4). Unlike
// Mailbox/Email, which are always reconstructed from a live IMAP scan,
// submissions have no IMAP-side representation - this table is their only
// storage, so EmailSubmission/get and /changes are served entirely from
// here.
type Submission struct {
	ID         string
	EmailID    string
	IdentityID string
	ThreadID   string
	MailFrom   string
	RcptTo     []string
	SendAt     time.Time
	UndoStatus string
}

// NewSubmissionID mints a new opaque submission id.
func NewSubmissionID() (string, error) {
	return randomID()
}

func (s *Store) CreateSubmission(ctx context.Context, account string, sub Submission) error {
	rcptTo, err := json.Marshal(sub.RcptTo)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO submissions (account, id, email_id, identity_id, thread_id, mail_from, rcpt_to, send_at, undo_status)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		account, sub.ID, sub.EmailID, sub.IdentityID, sub.ThreadID, sub.MailFrom, string(rcptTo), sub.SendAt, sub.UndoStatus)
	return err
}

func (s *Store) GetSubmission(ctx context.Context, account, id string) (*Submission, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, email_id, identity_id, thread_id, mail_from, rcpt_to, send_at, undo_status
FROM submissions WHERE account = ? AND id = ?`, account, id)
	sub, err := scanSubmission(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sub, err
}

func (s *Store) ListSubmissions(ctx context.Context, account string) ([]Submission, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, email_id, identity_id, thread_id, mail_from, rcpt_to, send_at, undo_status
FROM submissions WHERE account = ? ORDER BY id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Submission
	for rows.Next() {
		sub, err := scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sub)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSubmission(ctx context.Context, account, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM submissions WHERE account = ? AND id = ?`, account, id)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSubmission(row rowScanner) (*Submission, error) {
	var sub Submission
	var rcptTo string
	if err := row.Scan(&sub.ID, &sub.EmailID, &sub.IdentityID, &sub.ThreadID, &sub.MailFrom, &rcptTo, &sub.SendAt, &sub.UndoStatus); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(rcptTo), &sub.RcptTo); err != nil {
		return nil, err
	}
	return &sub, nil
}
