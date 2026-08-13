package jmapmail

import (
	"reflect"
	"testing"
)

func TestDedupeIDsPreservesOrderDropsRepeats(t *testing.T) {
	got := dedupeIDs([]string{"a", "b", "a", "c", "b"})
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDedupeIDsEmpty(t *testing.T) {
	got := dedupeIDs(nil)
	if len(got) != 0 {
		t.Fatalf("expected empty slice, got %v", got)
	}
}

func TestNeedsBodyContent(t *testing.T) {
	cases := []struct {
		name       string
		properties *[]string
		want       bool
	}{
		{"nil properties means all properties", nil, true},
		{"metadata only", &[]string{"id", "threadId", "subject"}, false},
		{"bodyStructure requested", &[]string{"id", "bodyStructure"}, true},
		{"textBody requested", &[]string{"textBody"}, true},
		{"htmlBody requested", &[]string{"htmlBody"}, true},
		{"bodyValues requested", &[]string{"bodyValues"}, true},
		{"preview requested", &[]string{"preview"}, true},
		{"hasAttachment requested", &[]string{"hasAttachment"}, true},
		{"empty properties list", &[]string{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := needsBodyContent(c.properties); got != c.want {
				t.Fatalf("needsBodyContent(%v) = %v, want %v", c.properties, got, c.want)
			}
		})
	}
}
