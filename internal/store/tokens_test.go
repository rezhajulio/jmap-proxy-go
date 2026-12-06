package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tokenTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.UpsertAccount(context.Background(), &Account{Email: "a@example.com", LoginUser: "a@example.com",
		IMAPHost: "h", IMAPPort: 993, IMAPSecurity: "ssl", SMTPHost: "h", SMTPPort: 465, SMTPSecurity: "ssl", EncryptedPassword: "x"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTokenLifecycle(t *testing.T) {
	s := tokenTestStore(t)
	ctx := context.Background()

	tok, id, err := s.CreateToken(ctx, "a@example.com", "ro", "agent")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok, TokenPrefix) {
		t.Fatalf("token %q lacks prefix", tok)
	}

	// Only the hash is stored.
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM tokens WHERE token_hash = ?`, tok).Scan(&n); err != nil || n != 0 {
		t.Fatalf("plaintext token found in tokens table (n=%d, err=%v)", n, err)
	}

	got, err := s.LookupToken(ctx, tok, "1.2.3.4", 90)
	if err != nil || got.Account != "a@example.com" || got.Scope != "ro" || got.ID != id {
		t.Fatalf("lookup = %+v, %v", got, err)
	}
	toks, _ := s.ListTokens(ctx, "")
	if len(toks) != 1 || toks[0].LastUsed == nil || toks[0].LastIP != "1.2.3.4" {
		t.Fatalf("list = %+v", toks)
	}

	if _, err := s.LookupToken(ctx, tok+"x", "", 90); err != ErrNotFound {
		t.Fatalf("wrong token: %v", err)
	}
	if _, err := s.LookupToken(ctx, "notprefixed", "", 90); err != ErrNotFound {
		t.Fatalf("unprefixed token: %v", err)
	}

	ok, err := s.RevokeToken(ctx, id)
	if err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if _, err := s.LookupToken(ctx, tok, "", 90); err != ErrNotFound {
		t.Fatalf("revoked token still valid: %v", err)
	}
}

func TestTokenValidation(t *testing.T) {
	s := tokenTestStore(t)
	ctx := context.Background()
	if _, _, err := s.CreateToken(ctx, "a@example.com", "admin", ""); err != ErrBadScope {
		t.Fatalf("bad scope: %v", err)
	}
	if _, _, err := s.CreateToken(ctx, "nobody@example.com", "ro", ""); err != ErrNotFound {
		t.Fatalf("unknown account: %v", err)
	}
}

func TestTokenIdleExpiry(t *testing.T) {
	s := tokenTestStore(t)
	ctx := context.Background()
	tok, id, _ := s.CreateToken(ctx, "a@example.com", "rw", "")
	old := time.Now().Add(-100 * 24 * time.Hour).UTC()
	if _, err := s.db.Exec(`UPDATE tokens SET created_at = ?, last_used = ? WHERE id = ?`, old, old, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LookupToken(ctx, tok, "", 0); err != nil {
		t.Fatalf("idleDays=0 must not expire: %v", err)
	}
	// that lookup refreshed last_used; age it again
	if _, err := s.db.Exec(`UPDATE tokens SET last_used = ? WHERE id = ?`, old, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LookupToken(ctx, tok, "", 90); err != ErrNotFound {
		t.Fatalf("idle token accepted: %v", err)
	}
	if toks, _ := s.ListTokens(ctx, ""); len(toks) != 0 {
		t.Fatalf("expired token not deleted: %+v", toks)
	}
}

func TestDeleteAccountRemovesTokens(t *testing.T) {
	s := tokenTestStore(t)
	ctx := context.Background()
	tok, _, _ := s.CreateToken(ctx, "a@example.com", "ro", "")
	ok, err := s.DeleteAccount(ctx, "a@example.com")
	if err != nil || !ok {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if _, err := s.LookupToken(ctx, tok, "", 90); err != ErrNotFound {
		t.Fatalf("token survived account delete: %v", err)
	}
	if accts, _ := s.ListAccounts(ctx); len(accts) != 0 {
		t.Fatalf("accounts = %+v", accts)
	}
}

func TestRevokeAccountTokens(t *testing.T) {
	s := tokenTestStore(t)
	ctx := context.Background()
	s.CreateToken(ctx, "a@example.com", "ro", "")
	s.CreateToken(ctx, "a@example.com", "rw", "")
	n, err := s.RevokeAccountTokens(ctx, "a@example.com")
	if err != nil || n != 2 {
		t.Fatalf("revoked %d, %v", n, err)
	}
}
