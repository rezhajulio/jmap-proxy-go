package jmapserver

import (
	"encoding/json"
	"net/http"
)

const problemContentType = "application/problem+json"

func writeProblem(w http.ResponseWriter, p *ProblemDetail) {
	w.Header().Set("Content-Type", problemContentType)
	w.WriteHeader(p.Status)
	json.NewEncoder(w).Encode(p)
}

// Server wires the Router, Authenticator, and session-object builder into
// http.Handlers for /.well-known/jmap, /session, and /jmap.
type Server struct {
	Router  *Router
	Auth    Authenticator
	BaseURL string
	// Blobs backs the /upload and /download endpoints. Nil means those
	// endpoints are unavailable (handlers not registered).
	Blobs BlobBackend
	// States backs the /eventsource endpoint. Nil means it's unavailable.
	States StateProvider
	// SessionState returns the current sessionState token for an account
	// (RFC 8620 §2, changes whenever anything in the session object would
	// change - e.g. a mailbox is added).
	SessionState func(accountID string) string
	// PrepareContext runs once per POST /jmap request, after auth and
	// before any method call, to attach account-specific state (e.g. an
	// IMAP connection) to ctx.Values. If it returns an error the request
	// fails with a serverFail-shaped problem response. The returned
	// cleanup, if non-nil, runs after every method call in the batch has
	// been dispatched. Optional.
	PrepareContext func(ctx *CallContext) (cleanup func(), err error)
}

// CORSMiddleware adds a permissive CORS policy (Access-Control-Allow-Origin:
// *) so browser-based JMAP clients on other origins can reach this server.
// Preflight OPTIONS requests are answered directly, ahead of auth.
func CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WellKnownHandler implements GET /.well-known/jmap -> 301 -> /session.
func (s *Server) WellKnownHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, s.BaseURL+"/session", http.StatusMovedPermanently)
	}
}

// SessionHandler implements GET /session.
func (s *Server) SessionHandler() http.HandlerFunc {
	return requireBasicAuth(s.Auth, func(w http.ResponseWriter, r *http.Request, username string) {
		state := s.SessionState(username)
		session := BuildSession(s.BaseURL, username, state)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(session)
	})
}

// JMAPHandler implements POST /jmap.
func (s *Server) JMAPHandler() http.HandlerFunc {
	return requireBasicAuth(s.Auth, func(w http.ResponseWriter, r *http.Request, username string) {
		if r.Method != http.MethodPost {
			writeProblem(w, problem("notRequest", http.StatusMethodNotAllowed, "POST required"))
			return
		}

		var req Request
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&req); err != nil {
			writeProblem(w, problem("notJSON", http.StatusBadRequest, err.Error()))
			return
		}

		if p := s.Router.ValidateRequest(&req); p != nil {
			writeProblem(w, p)
			return
		}

		ctx := &CallContext{AccountID: username, Username: username, Values: map[string]any{}}
		if s.PrepareContext != nil {
			cleanup, err := s.PrepareContext(ctx)
			if cleanup != nil {
				defer cleanup()
			}
			if err != nil {
				writeProblem(w, problem("serverFail", http.StatusInternalServerError, err.Error()))
				return
			}
		}
		responses, createdIDs := s.Router.Dispatch(ctx, &req)

		resp := Response{
			MethodResponses: responses,
			CreatedIDs:      createdIDs,
			SessionState:    s.SessionState(username),
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
}
