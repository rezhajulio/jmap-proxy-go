package jmapserver

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Authenticator verifies a username/password pair against stored account
// credentials. Implementations must decrypt the stored credential before
// comparing (see jmap-perl PR #64 — comparing the encrypted blob against the
// plaintext request password can never succeed).
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (ok bool, err error)
}

// Token scopes. A read-only token may only call read methods (see
// IsReadMethod); a read-write token may call anything.
const (
	ScopeReadOnly  = "ro"
	ScopeReadWrite = "rw"
)

// TokenAuthenticator resolves a bearer token to the account it belongs to
// and its scope. ok is false for unknown, revoked, or idle-expired tokens.
type TokenAuthenticator interface {
	AuthenticateToken(ctx context.Context, token, clientIP string) (account, scope string, ok bool, err error)
}

type ctxKey int

const scopeKey ctxKey = iota

// scopeFromRequest returns the scope the request authenticated with. Basic
// auth (the mailbox password itself) is always read-write.
func scopeFromRequest(r *http.Request) string {
	if s, ok := r.Context().Value(scopeKey).(string); ok {
		return s
	}
	return ScopeReadWrite
}

// IsReadMethod reports whether a JMAP method only reads data. This is an
// allowlist: anything not matching is treated as a write and refused for
// read-only tokens.
func IsReadMethod(name string) bool {
	if name == "Core/echo" {
		return true
	}
	for _, suffix := range []string{"/get", "/query", "/changes", "/queryChanges", "/parse"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// failLimiter counts failed auth attempts per client IP in a sliding window.
type failLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
}

func newFailLimiter(max int, window time.Duration) *failLimiter {
	return &failLimiter{max: max, window: window, fails: map[string][]time.Time{}}
}

func (l *failLimiter) prune(ip string, now time.Time) []time.Time {
	kept := l.fails[ip][:0]
	for _, t := range l.fails[ip] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, ip)
		return nil
	}
	l.fails[ip] = kept
	return kept
}

func (l *failLimiter) blocked(ip string) bool {
	if l == nil || l.max <= 0 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(ip, time.Now())) >= l.max
}

func (l *failLimiter) fail(ip string) {
	if l == nil || l.max <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.prune(ip, now)
	l.fails[ip] = append(l.fails[ip], now)
}

// clientIP returns the caller's IP. With trustForwardedFor it uses the last
// X-Forwarded-For entry (the one appended by the nearest reverse proxy);
// only enable that when the proxy is trusted and always sets the header.
func clientIP(r *http.Request, trustForwardedFor bool) string {
	if trustForwardedFor {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	return "", false
}

// requireAuth wraps a handler with RFC 8620 §2.1 authentication: a Bearer
// token (if Tokens is set) or Basic credentials (unless DisableBasicAuth).
// The scope the request authenticated with is attached to the request
// context; see scopeFromRequest.
func (s *Server) requireAuth(next func(w http.ResponseWriter, r *http.Request, username string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.initLimiter()
		ip := clientIP(r, s.TrustForwardedFor)
		if s.limiterV.blocked(ip) {
			w.Header().Set("Retry-After", "900")
			writeProblem(w, problem("tooManyRequests", http.StatusTooManyRequests, "too many failed authentication attempts"))
			return
		}

		username, scope, ok := "", "", false
		if token, isBearer := bearerToken(r); isBearer {
			if s.Tokens != nil {
				acct, sc, valid, err := s.Tokens.AuthenticateToken(r.Context(), token, ip)
				if err == nil && valid {
					username, scope, ok = acct, sc, true
				}
			}
		} else if u, p, hasBasic := r.BasicAuth(); hasBasic && !s.DisableBasicAuth && s.Auth != nil {
			verified, err := s.Auth.Authenticate(r.Context(), u, p)
			if err == nil && verified {
				username, scope, ok = u, ScopeReadWrite, true
			}
		}

		if !ok {
			// Only count attempts that presented credentials.
			if r.Header.Get("Authorization") != "" {
				s.limiterV.fail(ip)
			}
			if !s.DisableBasicAuth {
				w.Header().Add("WWW-Authenticate", `Basic realm="jmap"`)
			}
			if s.Tokens != nil {
				w.Header().Add("WWW-Authenticate", `Bearer realm="jmap"`)
			}
			writeProblem(w, problem("unauthorized", http.StatusUnauthorized, "invalid credentials"))
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), scopeKey, scope))
		next(w, r, username)
	}
}
