package jmapserver

import (
	"context"
	"net/http"
)

// Authenticator verifies a username/password pair against stored account
// credentials. Implementations must decrypt the stored credential before
// comparing (see jmap-perl PR #64 — comparing the encrypted blob against the
// plaintext request password can never succeed).
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (ok bool, err error)
}

// requireBasicAuth wraps a handler with RFC 8620 §2.1 Basic-auth enforcement.
func requireBasicAuth(auth Authenticator, next func(w http.ResponseWriter, r *http.Request, username string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if ok {
			verified, err := auth.Authenticate(r.Context(), username, password)
			if err != nil || !verified {
				ok = false
			}
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="jmap"`)
			writeProblem(w, problem("unauthorized", http.StatusUnauthorized, "invalid credentials"))
			return
		}
		next(w, r, username)
	}
}
