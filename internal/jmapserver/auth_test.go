package jmapserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeBasic struct{}

func (fakeBasic) Authenticate(_ context.Context, u, p string) (bool, error) {
	return u == "a@example.com" && p == "mailbox-pass", nil
}

type fakeTokens map[string][2]string // token -> account, scope

func (f fakeTokens) AuthenticateToken(_ context.Context, tok, _ string) (string, string, bool, error) {
	v, ok := f[tok]
	return v[0], v[1], ok, nil
}

func authTestServer() *Server {
	return &Server{
		Auth:         fakeBasic{},
		Tokens:       fakeTokens{"jpt_ro": {"a@example.com", ScopeReadOnly}, "jpt_rw": {"a@example.com", ScopeReadWrite}},
		BaseURL:      "http://x",
		SessionState: func(string) string { return "s" },
		Router: func() *Router {
			r := NewRouter()
			RegisterCoreMethods(r)
			ok := func(*CallContext, []byte) (any, error) { return map[string]any{"ran": true}, nil }
			for _, m := range []string{"Email/get", "Email/query", "Email/changes", "Email/queryChanges", "Mailbox/get",
				"Email/set", "Mailbox/set", "Email/import", "Email/copy", "EmailSubmission/set", "Identity/get"} {
				r.Handle(m, func(c *CallContext, a json.RawMessage) (any, error) { return ok(c, nil) })
			}
			return r
		}(),
		AuthFailMax: 3,
	}
}

func doReq(h http.Handler, method, path, authz, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	req.RemoteAddr = "9.9.9.9:1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func basicHeader(u, p string) string {
	r := httptest.NewRequest("GET", "/", nil)
	r.SetBasicAuth(u, p)
	return r.Header.Get("Authorization")
}

func TestBearerSession(t *testing.T) {
	s := authTestServer()
	h := s.SessionHandler()
	if w := doReq(h, "GET", "/session", "Bearer jpt_ro", ""); w.Code != 200 {
		t.Fatalf("bearer ro session: %d", w.Code)
	}
	if w := doReq(h, "GET", "/session", "bearer jpt_rw", ""); w.Code != 200 {
		t.Fatalf("lowercase scheme: %d", w.Code)
	}
	if w := doReq(h, "GET", "/session", basicHeader("a@example.com", "mailbox-pass"), ""); w.Code != 200 {
		t.Fatalf("basic still works: %d", w.Code)
	}
	w := doReq(h, "GET", "/session", "Bearer nope", "")
	if w.Code != 401 {
		t.Fatalf("bad token: %d", w.Code)
	}
	if got := w.Header().Values("WWW-Authenticate"); len(got) != 2 {
		t.Fatalf("WWW-Authenticate = %v", got)
	}
	if w := doReq(h, "GET", "/session", "", ""); w.Code != 401 {
		t.Fatalf("no auth: %d", w.Code)
	}
}

func TestDisableBasicAuth(t *testing.T) {
	s := authTestServer()
	s.DisableBasicAuth = true
	h := s.SessionHandler()
	if w := doReq(h, "GET", "/session", basicHeader("a@example.com", "mailbox-pass"), ""); w.Code != 401 {
		t.Fatalf("basic accepted despite DisableBasicAuth: %d", w.Code)
	}
	if w := doReq(h, "GET", "/session", "Bearer jpt_rw", ""); w.Code != 200 {
		t.Fatalf("bearer: %d", w.Code)
	}
}

func TestBearerWithoutTokensConfigured(t *testing.T) {
	s := authTestServer()
	s.Tokens = nil
	if w := doReq(s.SessionHandler(), "GET", "/session", "Bearer jpt_rw", ""); w.Code != 401 {
		t.Fatalf("got %d", w.Code)
	}
}

func jmapBody(method string) string {
	return `{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:mail","urn:ietf:params:jmap:submission"],"methodCalls":[["` + method + `",{},"c1"]]}`
}

func TestScopeMatrix(t *testing.T) {
	s := authTestServer()
	h := s.JMAPHandler()
	cases := []struct {
		method    string
		roAllowed bool
	}{
		{"Core/echo", true},
		{"Email/get", true},
		{"Email/query", true},
		{"Email/changes", true},
		{"Email/queryChanges", true},
		{"Mailbox/get", true},
		{"Identity/get", true},
		{"Email/set", false},
		{"Mailbox/set", false},
		{"Email/import", false},
		{"Email/copy", false},
		{"EmailSubmission/set", false},
		{"Made/up", false},
	}
	for _, c := range cases {
		ro := doReq(h, "POST", "/jmap", "Bearer jpt_ro", jmapBody(c.method)).Body.String()
		denied := strings.Contains(ro, `"forbidden"`)
		if denied == c.roAllowed {
			t.Errorf("%s with ro token: allowed=%v, got body %s", c.method, c.roAllowed, ro)
		}
		rw := doReq(h, "POST", "/jmap", "Bearer jpt_rw", jmapBody(c.method)).Body.String()
		if strings.Contains(rw, `"forbidden"`) {
			t.Errorf("%s with rw token was forbidden: %s", c.method, rw)
		}
		basic := doReq(h, "POST", "/jmap", basicHeader("a@example.com", "mailbox-pass"), jmapBody(c.method)).Body.String()
		if strings.Contains(basic, `"forbidden"`) {
			t.Errorf("%s with basic auth was forbidden: %s", c.method, basic)
		}
	}
}

func TestReadOnlyBatchPartialDeny(t *testing.T) {
	s := authTestServer()
	body := `{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:mail"],"methodCalls":[["Email/get",{},"a"],["Email/set",{},"b"]]}`
	got := doReq(s.JMAPHandler(), "POST", "/jmap", "Bearer jpt_ro", body).Body.String()
	if !strings.Contains(got, `"ran":true`) || !strings.Contains(got, `"forbidden"`) {
		t.Fatalf("expected read to run and write to be forbidden: %s", got)
	}
}

func TestUploadForbiddenForReadOnly(t *testing.T) {
	s := authTestServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload/{accountId}", s.UploadHandler(1000))
	w := doReq(mux, "POST", "/upload/a@example.com", "Bearer jpt_ro", "data")
	if w.Code != http.StatusForbidden {
		t.Fatalf("ro upload: %d", w.Code)
	}
}

func TestAuthFailRateLimit(t *testing.T) {
	s := authTestServer()
	h := s.SessionHandler()
	for i := 0; i < 3; i++ {
		if w := doReq(h, "GET", "/session", "Bearer bad", ""); w.Code != 401 {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	// Now blocked, even with a valid token, from the same IP.
	if w := doReq(h, "GET", "/session", "Bearer jpt_rw", ""); w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", w.Code)
	}
}

func TestClientIPForwardedFor(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 7.7.7.7")
	if got := clientIP(r, false); got != "127.0.0.1" {
		t.Fatalf("untrusted: %s", got)
	}
	if got := clientIP(r, true); got != "7.7.7.7" {
		t.Fatalf("trusted: %s", got)
	}
}

func TestIsReadMethod(t *testing.T) {
	for _, m := range []string{"Email/get", "Thread/get", "SearchSnippet/get", "Email/parse", "Quota/get"} {
		if !IsReadMethod(m) {
			t.Errorf("%s should be read", m)
		}
	}
	for _, m := range []string{"Email/set", "Email/import", "Email/copy", "EmailSubmission/set", "", "get"} {
		if IsReadMethod(m) {
			t.Errorf("%s should not be read", m)
		}
	}
}
