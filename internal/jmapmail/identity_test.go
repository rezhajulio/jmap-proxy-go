package jmapmail

import "testing"

func TestSyntheticIdentity(t *testing.T) {
	id := syntheticIdentity("user@example.com")
	if id.Email != "user@example.com" {
		t.Fatalf("unexpected email: %s", id.Email)
	}
	if id.ID == "" {
		t.Fatal("expected a non-empty id")
	}
	if id.MayDelete {
		t.Fatal("the synthetic identity should not be deletable")
	}
}

func TestIdentityIDStableAndDistinctPerAccount(t *testing.T) {
	id1 := identityID("a@example.com")
	id2 := identityID("a@example.com")
	id3 := identityID("b@example.com")
	if id1 != id2 {
		t.Fatal("expected the same account to get the same identity id")
	}
	if id1 == id3 {
		t.Fatal("expected different accounts to get different identity ids")
	}
}
