package credentials

import (
	"crypto/rand"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	s := testStore(t)
	stored, err := s.Encrypt("hunter2")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Decrypt(stored)
	if err != nil {
		t.Fatal(err)
	}
	if got != "hunter2" {
		t.Fatalf("got %q, want %q", got, "hunter2")
	}
}

// TestNeverComparePlaintextAgainstStored guards against reintroducing
// jmap-perl PR #64: the stored value must never equal the plaintext
// password directly, so any code path that compares them without going
// through Decrypt first is guaranteed to fail closed, not silently pass.
func TestNeverComparePlaintextAgainstStored(t *testing.T) {
	s := testStore(t)
	password := "hunter2"
	stored, err := s.Encrypt(password)
	if err != nil {
		t.Fatal(err)
	}
	if stored == password {
		t.Fatal("stored credential must never equal the plaintext password")
	}
}

func TestDecryptRejectsNonEnc1(t *testing.T) {
	s := testStore(t)
	if _, err := s.Decrypt("plaintext-password"); err == nil {
		t.Fatal("expected error decrypting a non-enc1 value, got nil")
	}
}

func TestDecryptWrongKeyFails(t *testing.T) {
	s1 := testStore(t)
	s2 := testStore(t)
	stored, err := s1.Encrypt("hunter2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Decrypt(stored); err == nil {
		t.Fatal("expected decrypt with wrong key to fail")
	}
}

func TestNewStoreRejectsBadKeyLength(t *testing.T) {
	if _, err := NewStore([]byte("too-short")); err == nil {
		t.Fatal("expected error for short key")
	}
}
