package jmapmail

import (
	"strings"
	"testing"
)

func addr(email string) EmailAddress { return EmailAddress{Email: email} }

func TestBuildMIMERequiresFrom(t *testing.T) {
	_, err := buildMIME(emailCreate{
		To:         []EmailAddress{addr("to@example.com")},
		TextBody:   []EmailBodyPart{{PartID: "1"}},
		BodyValues: map[string]EmailBodyValue{"1": {Value: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error when from is missing")
	}
}

func TestBuildMIMERequiresBody(t *testing.T) {
	_, err := buildMIME(emailCreate{From: []EmailAddress{addr("from@example.com")}})
	if err == nil {
		t.Fatal("expected error when neither textBody nor htmlBody resolve to a bodyValue")
	}
}

func TestBuildMIMETextOnly(t *testing.T) {
	raw, err := buildMIME(emailCreate{
		From:       []EmailAddress{addr("from@example.com")},
		To:         []EmailAddress{addr("to@example.com")},
		Subject:    "Hello",
		TextBody:   []EmailBodyPart{{PartID: "1"}},
		BodyValues: map[string]EmailBodyValue{"1": {Value: "hello world"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, "From: <from@example.com>") && !strings.Contains(s, "From: from@example.com") {
		t.Fatalf("expected From header, got:\n%s", s)
	}
	if !strings.Contains(s, "Subject: Hello") {
		t.Fatalf("expected Subject header, got:\n%s", s)
	}
	if !strings.Contains(s, "hello world") {
		t.Fatalf("expected body content, got:\n%s", s)
	}
	if !strings.Contains(s, "Message-Id:") && !strings.Contains(s, "Message-ID:") {
		t.Fatalf("expected a generated Message-ID, got:\n%s", s)
	}
}

func TestBuildMIMETextAndHTMLAlternative(t *testing.T) {
	raw, err := buildMIME(emailCreate{
		From:     []EmailAddress{addr("from@example.com")},
		TextBody: []EmailBodyPart{{PartID: "t"}},
		HTMLBody: []EmailBodyPart{{PartID: "h"}},
		BodyValues: map[string]EmailBodyValue{
			"t": {Value: "plain version"},
			"h": {Value: "<p>html version</p>"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, "multipart/alternative") {
		t.Fatalf("expected multipart/alternative, got:\n%s", s)
	}
	if !strings.Contains(s, "plain version") || !strings.Contains(s, "<p>html version</p>") {
		t.Fatalf("expected both body variants present, got:\n%s", s)
	}
}
