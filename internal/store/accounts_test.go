package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestUpsertAndGetAccount(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	a := &Account{
		Email:             "user@example.com",
		LoginUser:         "user@example.com",
		IMAPHost:          "imap.example.com",
		IMAPPort:          993,
		IMAPSecurity:      "ssl",
		SMTPHost:          "smtp.example.com",
		SMTPPort:          465,
		SMTPSecurity:      "ssl",
		EncryptedPassword: "enc1:xxx",
	}
	if err := s.UpsertAccount(ctx, a); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetAccount(ctx, "user@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.IMAPHost != a.IMAPHost || got.SMTPPort != a.SMTPPort {
		t.Fatalf("got %+v, want %+v", got, a)
	}

	// Upsert again with a changed field, verify update rather than duplicate.
	a.IMAPPort = 143
	if err := s.UpsertAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetAccount(ctx, "user@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.IMAPPort != 143 {
		t.Fatalf("expected updated imap_port 143, got %d", got.IMAPPort)
	}
}

func TestGetAccountNotFound(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	_, err = s.GetAccount(context.Background(), "missing@example.com")
	if err != ErrNotFound {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}
