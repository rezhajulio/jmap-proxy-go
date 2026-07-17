// Package credentials encrypts account passwords at rest with AES-256-GCM,
// mirroring jmap-perl's CredentialStore design. Every comparison against a
// stored credential goes through Decrypt first (see jmap-perl PR #64: the
// bug was comparing the encrypted blob directly against the plaintext
// request password, which can never match).
package credentials

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const prefix = "enc1:"

// Store encrypts and decrypts credentials with a single master key.
type Store struct {
	key []byte // 32 bytes, AES-256
}

// NewStore builds a Store from a 32-byte master key.
func NewStore(masterKey []byte) (*Store, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(masterKey))
	}
	return &Store{key: masterKey}, nil
}

// Encrypt returns an "enc1:"-prefixed, base64-encoded ciphertext suitable
// for storing at rest.
func (s *Store) Encrypt(plaintext string) (string, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt. It rejects values that aren't in the "enc1:"
// format rather than silently treating them as plaintext, so a
// misconfigured or corrupted stored value fails closed instead of matching
// nothing (or worse, matching itself).
func (s *Store) Decrypt(stored string) (string, error) {
	if !strings.HasPrefix(stored, prefix) {
		return "", errors.New("stored credential is not in enc1 format")
	}
	sealed, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil {
		return "", fmt.Errorf("decode stored credential: %w", err)
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("stored credential is truncated")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt stored credential: %w", err)
	}
	return string(plaintext), nil
}
