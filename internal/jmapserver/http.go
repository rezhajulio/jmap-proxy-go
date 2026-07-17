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
	// SessionState returns the current sessionState token for an account
	// (RFC 8620 §2, changes whenever anything in the session object would
	// change - e.g. a mailbox is added).
	SessionState func(accountID string) string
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

		ctx := &CallContext{AccountID: username, Username: username}
		responses := s.Router.Dispatch(ctx, &req)

		resp := Response{
			MethodResponses: responses,
			CreatedIDs:      req.CreatedIDs,
			SessionState:    s.SessionState(username),
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
}
