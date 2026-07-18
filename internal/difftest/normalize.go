// Package difftest implements the Layer 2 differential-testing harness
// described in README.md: fire an identical JMAP request at a reference
// server and a candidate server, then structurally compare the two JSON
// responses after accounting for values each server legitimately mints
// independently (opaque IDs, state tokens, timestamps, Message-ID
// hostnames).
package difftest

import (
	"regexp"
	"strings"
	"time"
)

// idKeys are JMAP property names whose values are opaque IDs minted
// independently by each server (README.md "Normalization before diff").
var idKeys = map[string]bool{
	"id":           true,
	"blobId":       true,
	"threadId":     true,
	"mailboxId":    true,
	"emailId":      true,
	"submissionId": true,
	"accountId":    true,
	"mailboxIds":   true,
	"ids":          true,
	"emailIds":     true,
	"destroyed":    true, // Foo/set response: array of destroyed ids
	"updated":      true, // Foo/set response: map of updated id -> patch|null
	"notUpdated":   true, // Foo/set response: map of id -> SetError
	"notDestroyed": true, // Foo/set response: map of id -> SetError
}

// stateKeys are JMAP state tokens - opaque and server-specific, with no
// guaranteed relationship between the two servers' values.
var stateKeys = map[string]bool{
	"state":        true,
	"queryState":   true,
	"sessionState": true,
	"oldState":     true, // Foo/set, Foo/changes
	"newState":     true, // Foo/set, Foo/changes
}

// timestampKeys hold RFC 3339 timestamps that are compared for parseability
// and skew tolerance rather than literal equality. Note: "created" and
// "updated" are NOT here even though they sound date-ish - those names are
// taken by Foo/set's response maps (creationId/id -> object), which are
// never timestamps in JMAP Mail.
var timestampKeys = map[string]bool{
	"receivedAt": true,
	"sentAt":     true,
}

// messageIDKeys hold RFC 5322 Message-ID values (or lists thereof) whose
// hostname portion is server-specific.
var messageIDKeys = map[string]bool{
	"messageId": true, // JMAP Email "messageId" property (array of strings)
}

// MaxClockSkew is the maximum allowed difference between the reference and
// candidate's timestamps for the same logical event.
const MaxClockSkew = 5 * time.Minute

var messageIDHostRe = regexp.MustCompile(`^([^@]+@)(.+)$`)

// maskMessageIDHost masks the hostname portion of a bare RFC 5322
// Message-ID value (without angle brackets, as JMAP's "messageId" property
// stores it), which is legitimately server-specific.
func maskMessageIDHost(s string) string {
	if m := messageIDHostRe.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
		return m[1] + "<host>"
	}
	return s
}

// parseTimestamp parses an RFC 3339 timestamp as used by JMAP's UTCDate
// type.
func parseTimestamp(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, s)
}
