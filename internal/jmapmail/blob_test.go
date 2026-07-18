package jmapmail

import "testing"

func TestBlobIDForContentDeterministicAndDistinct(t *testing.T) {
	id1 := blobIDForContent([]byte("hello"))
	id2 := blobIDForContent([]byte("hello"))
	id3 := blobIDForContent([]byte("world"))
	if id1 != id2 {
		t.Fatal("expected identical content to produce identical blob ids")
	}
	if id1 == id3 {
		t.Fatal("expected different content to produce different blob ids")
	}
	if len(id1) != 64 {
		t.Fatalf("expected a 64-char hex sha256, got %d chars", len(id1))
	}
}
