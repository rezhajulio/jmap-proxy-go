package difftest

import (
	"encoding/json"
	"testing"
)

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDiffOldNewStateTreatedAsOpaque(t *testing.T) {
	ref := decode(t, `{"oldState":"7","newState":"8"}`)
	cand := decode(t, `{"oldState":"abc123","newState":"xyz789"}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs (oldState/newState are opaque), got %v", diffs)
	}
}

func TestDiffCreatedIDsValuesTreatedAsOpaque(t *testing.T) {
	ref := decode(t, `{"createdIds":{"c1":"ref-id-1"}}`)
	cand := decode(t, `{"createdIds":{"c1":"cand-id-1"}}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs (createdIds values are opaque), got %v", diffs)
	}
}

func TestDiffCreatedIDsKeysMustMatchLiterally(t *testing.T) {
	ref := decode(t, `{"createdIds":{"c1":"ref-id-1"}}`)
	cand := decode(t, `{"createdIds":{"c2":"cand-id-1"}}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff: creationId keys are client-chosen and must match literally")
	}
}

func TestDiffDestroyedTreatedAsOpaqueIDArray(t *testing.T) {
	ref := decode(t, `{"list":[{"id":"ref-M1"}],"destroyed":["ref-M1"]}`)
	cand := decode(t, `{"list":[{"id":"cand-M1"}],"destroyed":["cand-M1"]}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs (destroyed ids are opaque), got %v", diffs)
	}
}

// TestDiffFooSetCreatedUpdatedAreNotTimestamps guards against a real bug:
// Foo/set responses use "created"/"updated" for id->object maps, which
// must never be treated as RFC 3339 timestamp fields even though the
// names sound date-ish.
func TestDiffFooSetCreatedUpdatedAreNotTimestamps(t *testing.T) {
	ref := decode(t, `{"created":{"c1":{"id":"ref-1"}},"updated":{"ref-2":null}}`)
	cand := decode(t, `{"created":{"c1":{"id":"cand-1"}},"updated":{"cand-2":null}}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs, got %v", diffs)
	}
}

func TestDiffIdenticalNoDiff(t *testing.T) {
	ref := decode(t, `{"id":"M1","name":"Inbox"}`)
	cand := decode(t, `{"id":"M1","name":"Inbox"}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs, got %v", diffs)
	}
}

func TestDiffDifferentOpaqueIDsNoDiff(t *testing.T) {
	ref := decode(t, `{"list":[{"id":"ref-M1","name":"Inbox"},{"id":"ref-M2","name":"Sent"}]}`)
	cand := decode(t, `{"list":[{"id":"cand-M1","name":"Inbox"},{"id":"cand-M2","name":"Sent"}]}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs (ids should be treated as opaque), got %v", diffs)
	}
}

func TestDiffInconsistentIDMapping(t *testing.T) {
	// Reference "M1" maps to candidate "C1" the first time, but candidate
	// reuses "C1" for a different reference id the second time - a real bug.
	ref := decode(t, `{"a":{"id":"M1"},"b":{"id":"M2"}}`)
	cand := decode(t, `{"a":{"id":"C1"},"b":{"id":"C1"}}`)
	diffs := Diff("t", ref, cand)
	if len(diffs) == 0 {
		t.Fatal("expected a diff for inconsistent id mapping")
	}
}

func TestDiffThreadEmailIdsTreatedAsOpaque(t *testing.T) {
	ref := decode(t, `{"list":[{"id":"ref-e1"},{"id":"ref-e2"}],"emailIds":["ref-e1","ref-e2"]}`)
	cand := decode(t, `{"list":[{"id":"cand-e1"},{"id":"cand-e2"}],"emailIds":["cand-e1","cand-e2"]}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs (emailIds should be treated as opaque), got %v", diffs)
	}
}

func TestDiffMailboxIdsSetConsistency(t *testing.T) {
	ref := decode(t, `{"list":[{"id":"M1"},{"id":"M2"}],"mailboxIds":{"M1":true,"M2":true}}`)
	cand := decode(t, `{"list":[{"id":"C1"},{"id":"C2"}],"mailboxIds":{"C1":true,"C2":true}}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs, got %v", diffs)
	}
}

func TestDiffMailboxIdsSetMismatch(t *testing.T) {
	ref := decode(t, `{"list":[{"id":"M1"},{"id":"M2"}],"a":{"mailboxIds":{"M1":true}},"b":{"mailboxIds":{"M2":true}}}`)
	cand := decode(t, `{"list":[{"id":"C1"},{"id":"C2"}],"a":{"mailboxIds":{"C1":true}},"b":{"mailboxIds":{"C1":true}}}`)
	diffs := Diff("t", ref, cand)
	if len(diffs) == 0 {
		t.Fatal("expected a diff: candidate's second object references the wrong mailbox")
	}
}

func TestDiffStateTokenIgnoredIfNonEmpty(t *testing.T) {
	ref := decode(t, `{"state":"abc123"}`)
	cand := decode(t, `{"state":"totally-different-xyz"}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs, got %v", diffs)
	}
}

func TestDiffStateTokenEmptyFails(t *testing.T) {
	ref := decode(t, `{"state":""}`)
	cand := decode(t, `{"state":"abc"}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff for empty state token")
	}
}

func TestDiffTimestampWithinSkewOK(t *testing.T) {
	ref := decode(t, `{"receivedAt":"2026-07-17T12:00:00Z"}`)
	cand := decode(t, `{"receivedAt":"2026-07-17T12:00:30Z"}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs within skew tolerance, got %v", diffs)
	}
}

func TestDiffTimestampExceedsSkew(t *testing.T) {
	ref := decode(t, `{"receivedAt":"2026-07-17T12:00:00Z"}`)
	cand := decode(t, `{"receivedAt":"2026-07-17T13:00:00Z"}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff exceeding skew tolerance")
	}
}

func TestDiffTimestampUnparseable(t *testing.T) {
	ref := decode(t, `{"receivedAt":"not-a-date"}`)
	cand := decode(t, `{"receivedAt":"2026-07-17T12:00:00Z"}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff for unparseable reference timestamp")
	}
}

func TestDiffMessageIDHostMasked(t *testing.T) {
	ref := decode(t, `{"messageId":["abc123@ref-host.example"]}`)
	cand := decode(t, `{"messageId":["abc123@cand-host.example"]}`)
	if diffs := Diff("t", ref, cand); len(diffs) != 0 {
		t.Fatalf("expected no diffs (host masked), got %v", diffs)
	}
}

func TestDiffMessageIDLocalPartMismatch(t *testing.T) {
	ref := decode(t, `{"messageId":["abc123@host.example"]}`)
	cand := decode(t, `{"messageId":["xyz789@host.example"]}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff for differing local part")
	}
}

func TestDiffFieldOnlyInOneSide(t *testing.T) {
	ref := decode(t, `{"a":1}`)
	cand := decode(t, `{"a":1,"b":2}`)
	diffs := Diff("t", ref, cand)
	if len(diffs) != 1 || diffs[0].Reason != "field only in candidate" {
		t.Fatalf("expected exactly one 'field only in candidate' diff, got %v", diffs)
	}
}

func TestDiffArrayLengthMismatch(t *testing.T) {
	ref := decode(t, `{"list":[1,2,3]}`)
	cand := decode(t, `{"list":[1,2]}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff for array length mismatch")
	}
}

func TestDiffPlainValueMismatch(t *testing.T) {
	ref := decode(t, `{"name":"Inbox"}`)
	cand := decode(t, `{"name":"Boxin"}`)
	if diffs := Diff("t", ref, cand); len(diffs) == 0 {
		t.Fatal("expected a diff for mismatched plain string value")
	}
}
