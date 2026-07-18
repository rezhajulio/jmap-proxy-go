package jmapmail

import (
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestKeywordsToFlagsWellKnown(t *testing.T) {
	flags := keywordsToFlags(map[string]bool{"$seen": true, "$flagged": true})
	has := func(f imap.Flag) bool {
		for _, x := range flags {
			if x == f {
				return true
			}
		}
		return false
	}
	if !has(imap.FlagSeen) || !has(imap.FlagFlagged) {
		t.Fatalf("expected \\Seen and \\Flagged, got %v", flags)
	}
}

func TestKeywordsToFlagsIgnoresFalseEntries(t *testing.T) {
	flags := keywordsToFlags(map[string]bool{"$seen": false})
	if len(flags) != 0 {
		t.Fatalf("expected no flags for a false-valued keyword, got %v", flags)
	}
}

func TestKeywordsToFlagsCustomKeyword(t *testing.T) {
	flags := keywordsToFlags(map[string]bool{"nonjunk": true})
	if len(flags) != 1 || flags[0] != imap.Flag("nonjunk") {
		t.Fatalf("expected custom keyword passed through, got %v", flags)
	}
}

func TestKeywordToFlagRoundTripsWithKeywordsFromFlags(t *testing.T) {
	// keywordsFromFlags lowercases custom flags; keywordToFlag must accept
	// that lowercased form back, since it's what Email/set patches contain.
	kw := keywordsFromFlags([]imap.Flag{"NonJunk"})
	for keyword := range kw {
		if keywordToFlag(keyword) != imap.Flag(keyword) {
			t.Fatalf("expected passthrough for custom keyword %q", keyword)
		}
	}
}
