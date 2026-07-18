package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestCreateGetSubmission(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()

	sub := Submission{
		ID:         "sub1",
		EmailID:    "email1",
		IdentityID: "identity1",
		ThreadID:   "thread1",
		MailFrom:   "sender@example.com",
		RcptTo:     []string{"a@example.com", "b@example.com"},
		SendAt:     time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		UndoStatus: "final",
	}
	if err := s.CreateSubmission(ctx, "acct", sub); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetSubmission(ctx, "acct", "sub1")
	if err != nil {
		t.Fatal(err)
	}
	if got.EmailID != sub.EmailID || got.MailFrom != sub.MailFrom || got.UndoStatus != sub.UndoStatus {
		t.Fatalf("got %+v, want %+v", got, sub)
	}
	if !reflect.DeepEqual(got.RcptTo, sub.RcptTo) {
		t.Fatalf("got rcptTo %v, want %v", got.RcptTo, sub.RcptTo)
	}
}

func TestGetSubmissionNotFound(t *testing.T) {
	s := testStoreForChangelog(t)
	_, err := s.GetSubmission(context.Background(), "acct", "missing")
	if err != ErrNotFound {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestListSubmissionsScopedPerAccount(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	base := Submission{EmailID: "e", IdentityID: "i", ThreadID: "t", MailFrom: "f@example.com", RcptTo: []string{"r@example.com"}, SendAt: time.Now(), UndoStatus: "final"}

	sub1 := base
	sub1.ID = "s1"
	if err := s.CreateSubmission(ctx, "acct1", sub1); err != nil {
		t.Fatal(err)
	}
	sub2 := base
	sub2.ID = "s2"
	if err := s.CreateSubmission(ctx, "acct2", sub2); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListSubmissions(ctx, "acct1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "s1" {
		t.Fatalf("got %+v, want exactly [s1]", list)
	}
}

func TestDeleteSubmission(t *testing.T) {
	s := testStoreForChangelog(t)
	ctx := context.Background()
	sub := Submission{ID: "s1", EmailID: "e", IdentityID: "i", ThreadID: "t", MailFrom: "f@example.com", RcptTo: []string{"r@example.com"}, SendAt: time.Now(), UndoStatus: "final"}
	if err := s.CreateSubmission(ctx, "acct", sub); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSubmission(ctx, "acct", "s1"); err != nil {
		t.Fatal(err)
	}
	_, err := s.GetSubmission(ctx, "acct", "s1")
	if err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestNewSubmissionIDDistinct(t *testing.T) {
	id1, err := NewSubmissionID()
	if err != nil {
		t.Fatal(err)
	}
	id2, err := NewSubmissionID()
	if err != nil {
		t.Fatal(err)
	}
	if id1 == id2 {
		t.Fatal("expected distinct ids")
	}
}
