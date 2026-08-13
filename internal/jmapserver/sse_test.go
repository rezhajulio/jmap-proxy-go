package jmapserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

type sseTestAuth struct{}

func (sseTestAuth) Authenticate(context.Context, string, string) (bool, error) { return true, nil }

type sseTestStates struct{}

func (sseTestStates) AccountStates(context.Context, string, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func TestEventSourceDisablesProxyBuffering(t *testing.T) {
	s := &Server{Auth: sseTestAuth{}, States: sseTestStates{}}
	req := httptest.NewRequest(http.MethodGet, "/eventsource?closeafter=state", nil)
	req.SetBasicAuth("user", "password")
	rec := httptest.NewRecorder()

	s.EventSourceHandler().ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q, want no", got)
	}
}

func TestParseSSETypesEmptyMeansWildcard(t *testing.T) {
	got := parseSSETypes("")
	if !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("got %v, want [*]", got)
	}
}

func TestParseSSETypesExplicitWildcard(t *testing.T) {
	got := parseSSETypes("*")
	if !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("got %v, want [*]", got)
	}
}

func TestParseSSETypesCommaList(t *testing.T) {
	got := parseSSETypes("Mailbox, Email,Thread")
	want := []string{"Mailbox", "Email", "Thread"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestStatesEqual(t *testing.T) {
	a := map[string]string{"Mailbox": "1", "Email": "2"}
	b := map[string]string{"Mailbox": "1", "Email": "2"}
	c := map[string]string{"Mailbox": "1", "Email": "3"}
	d := map[string]string{"Mailbox": "1"}

	if !statesEqual(a, b) {
		t.Fatal("expected equal maps to compare equal")
	}
	if statesEqual(a, c) {
		t.Fatal("expected differing values to compare unequal")
	}
	if statesEqual(a, d) {
		t.Fatal("expected differing sizes to compare unequal")
	}
}

func TestWriteSSEEventFormat(t *testing.T) {
	rec := httptest.NewRecorder()
	writeSSEEvent(rec, "ping", pingPayload{Interval: 30})
	got := rec.Body.String()
	want := "event: ping\ndata: {\"interval\":30}\n\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
