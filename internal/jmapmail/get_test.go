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
