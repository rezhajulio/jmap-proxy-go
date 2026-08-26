package jmapserver

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDispatchEcho(t *testing.T) {
	r := NewRouter()
	RegisterCoreMethods(r)

	req := &Request{
		Using: []string{CapCore},
		MethodCalls: []MethodCall{
			{Name: "Core/echo", Args: json.RawMessage(`{"hello":"world"}`), ID: "c1"},
		},
	}
	if p := r.ValidateRequest(req); p != nil {
		t.Fatalf("unexpected validation error: %+v", p)
	}

	responses, _ := r.Dispatch(&CallContext{AccountID: "a"}, req)
	if len(responses) != 1 {
		t.Fatalf("expected 1 response, got %d", len(responses))
	}
	if responses[0].Name != "Core/echo" || responses[0].ID != "c1" {
		t.Fatalf("unexpected response envelope: %+v", responses[0])
	}
	var got map[string]string
	if err := json.Unmarshal(responses[0].Args, &got); err != nil {
		t.Fatal(err)
	}
	if got["hello"] != "world" {
		t.Fatalf("echo did not round-trip: %+v", got)
	}
}

func TestDispatchUnknownMethod(t *testing.T) {
	r := NewRouter()
	req := &Request{
		Using: []string{CapCore},
		MethodCalls: []MethodCall{
			{Name: "Bogus/method", Args: json.RawMessage(`{}`), ID: "c1"},
		},
	}
	responses, _ := r.Dispatch(&CallContext{}, req)
	assertMethodError(t, responses[0], "unknownMethod")
}

func TestValidateRequestUnknownCapability(t *testing.T) {
	r := NewRouter()
	req := &Request{Using: []string{"urn:ietf:params:jmap:bogus"}, MethodCalls: []MethodCall{}}
	p := r.ValidateRequest(req)
	if p == nil || p.Type != "urn:ietf:params:jmap:error:unknownCapability" {
		t.Fatalf("expected unknownCapability problem, got %+v", p)
	}
}

func TestValidateRequestEmptyUsing(t *testing.T) {
	r := NewRouter()
	req := &Request{MethodCalls: []MethodCall{}}
	p := r.ValidateRequest(req)
	if p == nil || p.Type != "urn:ietf:params:jmap:error:notRequest" {
		t.Fatalf("expected notRequest problem, got %+v", p)
	}
}

func TestResultReference(t *testing.T) {
	r := NewRouter()
	r.Handle("Test/list", func(ctx *CallContext, args json.RawMessage) (any, error) {
		return map[string]any{"ids": []string{"m1", "m2", "m3"}}, nil
	})
	r.Handle("Test/get", func(ctx *CallContext, args json.RawMessage) (any, error) {
		var parsed struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal(args, &parsed); err != nil {
			return nil, err
		}
		return map[string]any{"received": parsed.IDs}, nil
	})

	req := &Request{
		Using: []string{CapCore},
		MethodCalls: []MethodCall{
			{Name: "Test/list", Args: json.RawMessage(`{}`), ID: "c1"},
			{Name: "Test/get", Args: json.RawMessage(`{"#ids":{"resultOf":"c1","name":"Test/list","path":"/ids"}}`), ID: "c2"},
		},
	}
	responses, _ := r.Dispatch(&CallContext{}, req)
	if len(responses) != 2 {
		t.Fatalf("expected 2 responses, got %d", len(responses))
	}
	var got struct {
		Received []string `json:"received"`
	}
	if err := json.Unmarshal(responses[1].Args, &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"m1", "m2", "m3"}
	if len(got.Received) != len(want) {
		t.Fatalf("got %v, want %v", got.Received, want)
	}
	for i := range want {
		if got.Received[i] != want[i] {
			t.Fatalf("got %v, want %v", got.Received, want)
		}
	}
}

func TestCreationIDSubstitution(t *testing.T) {
	r := NewRouter()
	r.Handle("Foo/set", func(ctx *CallContext, args json.RawMessage) (any, error) {
		return map[string]any{"created": map[string]any{"c1": map[string]any{"id": "server-assigned-id"}}}, nil
	})
	r.Handle("Bar/set", func(ctx *CallContext, args json.RawMessage) (any, error) {
		var parsed struct {
			FooID string `json:"fooId"`
		}
		if err := json.Unmarshal(args, &parsed); err != nil {
			return nil, err
		}
		return map[string]any{"received": parsed.FooID}, nil
	})

	req := &Request{
		Using: []string{CapCore},
		MethodCalls: []MethodCall{
			{Name: "Foo/set", Args: json.RawMessage(`{}`), ID: "call1"},
			{Name: "Bar/set", Args: json.RawMessage(`{"fooId":"#c1"}`), ID: "call2"},
		},
	}
	responses, createdIDs := r.Dispatch(&CallContext{}, req)

	if createdIDs["c1"] != "server-assigned-id" {
		t.Fatalf("expected createdIds to include c1 -> server-assigned-id, got %v", createdIDs)
	}

	var got struct {
		Received string `json:"received"`
	}
	if err := json.Unmarshal(responses[1].Args, &got); err != nil {
		t.Fatal(err)
	}
	if got.Received != "server-assigned-id" {
		t.Fatalf("expected #c1 substituted with server-assigned-id, got %q", got.Received)
	}
}

func TestCreationIDSubstitutionUnknownLeftAsIs(t *testing.T) {
	r := NewRouter()
	r.Handle("Bar/set", func(ctx *CallContext, args json.RawMessage) (any, error) {
		return map[string]any{"echo": string(args)}, nil
	})
	req := &Request{
		Using:       []string{CapCore},
		MethodCalls: []MethodCall{{Name: "Bar/set", Args: json.RawMessage(`{"fooId":"#unknown"}`), ID: "c1"}},
	}
	responses, _ := r.Dispatch(&CallContext{}, req)
	var got struct {
		Echo string `json:"echo"`
	}
	if err := json.Unmarshal(responses[0].Args, &got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Echo, "#unknown") {
		t.Fatalf("expected unknown creationId left as-is, got %q", got.Echo)
	}
}

func TestResultReferenceMissingSource(t *testing.T) {
	r := NewRouter()
	r.Handle("Test/get", func(ctx *CallContext, args json.RawMessage) (any, error) {
		return map[string]any{}, nil
	})
	req := &Request{
		Using: []string{CapCore},
		MethodCalls: []MethodCall{
			{Name: "Test/get", Args: json.RawMessage(`{"#ids":{"resultOf":"nope","name":"Test/list","path":"/ids"}}`), ID: "c1"},
		},
	}
	responses, _ := r.Dispatch(&CallContext{}, req)
	assertMethodError(t, responses[0], "invalidResultReference")
}

func TestMethodHandlerError(t *testing.T) {
	r := NewRouter()
	r.Handle("Test/fail", func(ctx *CallContext, args json.RawMessage) (any, error) {
		return nil, NewMethodError("invalidArguments", "bad stuff")
	})
	req := &Request{
		Using:       []string{CapCore},
		MethodCalls: []MethodCall{{Name: "Test/fail", Args: json.RawMessage(`{}`), ID: "c1"}},
	}
	responses, _ := r.Dispatch(&CallContext{}, req)
	assertMethodError(t, responses[0], "invalidArguments")
}

func assertMethodError(t *testing.T, call MethodCall, wantType string) {
	t.Helper()
	if call.Name != "error" {
		t.Fatalf("expected error response, got name %q", call.Name)
	}
	var got struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(call.Args, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != wantType {
		t.Fatalf("got error type %q, want %q", got.Type, wantType)
	}
}

func TestMethodCallJSONRoundTrip(t *testing.T) {
	raw := `["Core/echo",{"a":1},"c1"]`
	var call MethodCall
	if err := json.Unmarshal([]byte(raw), &call); err != nil {
		t.Fatal(err)
	}
	if call.Name != "Core/echo" || call.ID != "c1" {
		t.Fatalf("unexpected unmarshal: %+v", call)
	}
	out, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip MethodCall
	if err := json.Unmarshal(out, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.Name != call.Name || roundTrip.ID != call.ID {
		t.Fatalf("round trip mismatch: %+v vs %+v", roundTrip, call)
	}
}

func TestBuildSession(t *testing.T) {
	s := BuildSession("http://localhost:9000", "user@example.com", "abc")
	if s.APIURL != "http://localhost:9000/jmap" {
		t.Fatalf("unexpected apiUrl: %s", s.APIURL)
	}
	if s.PrimaryAccounts[CapMail] != "user@example.com" {
		t.Fatalf("unexpected primary account: %+v", s.PrimaryAccounts)
	}
	if _, ok := s.Accounts["user@example.com"]; !ok {
		t.Fatalf("expected account entry for user@example.com: %+v", s.Accounts)
	}
	if s.PrimaryAccounts[CapSubmission] != "user@example.com" {
		t.Fatalf("expected submission primary account: %+v", s.PrimaryAccounts)
	}
	if _, ok := s.Accounts["user@example.com"].AccountCapabilities[CapSubmission]; !ok {
		t.Fatalf("expected submission account capability advertised: %+v", s.Accounts["user@example.com"])
	}
}

func TestResultReferenceTrailingHashSpelling(t *testing.T) {
	r := NewRouter()
	r.Handle("Test/list", func(ctx *CallContext, args json.RawMessage) (any, error) {
		return map[string]any{"ids": []string{"a", "b"}}, nil
	})
	r.Handle("Test/get", func(ctx *CallContext, args json.RawMessage) (any, error) {
		var parsed struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal(args, &parsed); err != nil {
			return nil, err
		}
		return map[string]any{"received": parsed.IDs}, nil
	})

	req := &Request{
		Using: []string{CapCore},
		MethodCalls: []MethodCall{
			{Name: "Test/list", Args: json.RawMessage(`{}`), ID: "c1"},
			{Name: "Test/get", Args: json.RawMessage(`{"ids#":{"resultOf":"c1","name":"Test/list","path":"/ids"}}`), ID: "c2"},
		},
	}
	responses, _ := r.Dispatch(&CallContext{}, req)
	if len(responses) != 2 || responses[1].Name != "Test/get" {
		t.Fatalf("unexpected responses: %+v", responses)
	}
	var got struct {
		Received []string `json:"received"`
	}
	if err := json.Unmarshal(responses[1].Args, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Received) != 2 || got.Received[0] != "a" || got.Received[1] != "b" {
		t.Fatalf("trailing-# reference not resolved, got %v", got.Received)
	}
}
