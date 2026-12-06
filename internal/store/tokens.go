package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TokenPrefix marks bearer tokens so they are easy to spot in logs and
// secret scanners.
const TokenPrefix = "jpt_"

const tokenSchema = `
CREATE TABLE IF NOT EXISTS tokens (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	token_hash  TEXT NOT NULL UNIQUE,
	account     TEXT NOT NULL REFERENCES accounts(email) ON DELETE CASCADE,
	label       TEXT NOT NULL DEFAULT '',
	scope       TEXT NOT NULL CHECK (scope IN ('ro', 'rw')),
	created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	last_used   TIMESTAMP,
	last_ip     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS tokens_account ON tokens (account);`

// Token is one row of the tokens table. The secret itself is never stored,
// only its SHA-256.
type Token struct {
	ID        int64
	Account   string
	Label     string
	Scope     string
	CreatedAt time.Time
	LastUsed  *time.Time
	LastIP    string
}

var ErrBadScope = errors.New("scope must be ro or rw")

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateToken mints a new random token for an existing account and returns
// the plaintext, which is shown once and cannot be recovered later.
func (s *Store) CreateToken(ctx context.Context, account, scope, label string) (plaintext string, id int64, err error) {
	if scope != "ro" && scope != "rw" {
		return "", 0, ErrBadScope
	}
	if _, err := s.GetAccount(ctx, account); err != nil {
		return "", 0, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", 0, err
	}
	plaintext = TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO tokens (token_hash, account, label, scope) VALUES (?, ?, ?, ?)`,
		hashToken(plaintext), account, label, scope)
	if err != nil {
		return "", 0, fmt.Errorf("create token: %w", err)
	}
	id, err = res.LastInsertId()
	return plaintext, id, err
}

// ListTokens returns tokens (never secrets), optionally for one account.
func (s *Store) ListTokens(ctx context.Context, account string) ([]Token, error) {
	q := `SELECT id, account, label, scope, created_at, last_used, last_ip FROM tokens`
	var args []any
	if account != "" {
		q += ` WHERE account = ?`
		args = append(args, account)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Token
	for rows.Next() {
		var t Token
		var lastUsed sql.NullTime
		if err := rows.Scan(&t.ID, &t.Account, &t.Label, &t.Scope, &t.CreatedAt, &lastUsed, &t.LastIP); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			t.LastUsed = &lastUsed.Time
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeToken deletes a token by id and reports whether it existed.
func (s *Store) RevokeToken(ctx context.Context, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RevokeAccountTokens deletes every token of an account, returning the count.
func (s *Store) RevokeAccountTokens(ctx context.Context, account string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE account = ?`, account)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// LookupToken resolves a presented token. A token that has not been used (or
// created) within idleDays is deleted and reported as not found; idleDays <= 0
// disables expiry. On success last_used/last_ip are refreshed (at most once a
// minute per token, to avoid a write on every request).
func (s *Store) LookupToken(ctx context.Context, token, ip string, idleDays int) (*Token, error) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return nil, ErrNotFound
	}
	hash := hashToken(token)
	var t Token
	var storedHash string
	var lastUsed sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, token_hash, account, label, scope, created_at, last_used, last_ip FROM tokens WHERE token_hash = ?`,
		hash).Scan(&t.ID, &storedHash, &t.Account, &t.Label, &t.Scope, &t.CreatedAt, &lastUsed, &t.LastIP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(storedHash), []byte(hash)) != 1 {
		return nil, ErrNotFound
	}
	now := time.Now()
	last := t.CreatedAt
	if lastUsed.Valid {
		t.LastUsed = &lastUsed.Time
		last = lastUsed.Time
	}
	if idleDays > 0 && now.Sub(last) > time.Duration(idleDays)*24*time.Hour {
		s.db.ExecContext(ctx, `DELETE FROM tokens WHERE id = ?`, t.ID)
		return nil, ErrNotFound
	}
	if !lastUsed.Valid || now.Sub(last) > time.Minute || t.LastIP != ip {
		s.db.ExecContext(ctx, `UPDATE tokens SET last_used = ?, last_ip = ? WHERE id = ?`, now.UTC(), ip, t.ID)
	}
	return &t, nil
}

// ListAccounts returns every configured account without its password.
func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT email, login_user, imap_host, imap_port, imap_security,
       smtp_host, smtp_port, smtp_security FROM accounts ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.Email, &a.LoginUser, &a.IMAPHost, &a.IMAPPort, &a.IMAPSecurity,
			&a.SMTPHost, &a.SMTPPort, &a.SMTPSecurity); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAccount removes an account, its tokens, and its cached state.
func (s *Store) DeleteAccount(ctx context.Context, email string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	for _, table := range []string{"tokens", "state_transitions", "blobs", "mailbox_ids", "submissions", "mailbox_sync"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE account = ?", email); err != nil {
			return false, fmt.Errorf("delete %s: %w", table, err)
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE email = ?`, email)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, tx.Commit()
}
