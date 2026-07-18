package jmapmail

import (
	"path/filepath"
	"testing"

	"github.com/monperrus/jmap-proxy-go/internal/store"
)

// testResolver returns an idResolver backed by a fresh temp-file SQLite
// store, for tests that need real (persisted, rename-stable) mailbox ids
// rather than the pure name-encoding fromIMAPMailbox/fromIMAPEmail used
// before internal/store/mailbox_ids.go existed.
func testResolver(t *testing.T) *idResolver {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &idResolver{store: s, account: "test@example.com"}
}
