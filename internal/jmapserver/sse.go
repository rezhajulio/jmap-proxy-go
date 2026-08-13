package jmapserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// StateProvider computes the current state token for each requested JMAP
// type, for the SSE endpoint's push/poll loop.
type StateProvider interface {
	// AccountStates returns accountId -> (type name -> state) for exactly
	// the types requested ("*" expands to every type this server tracks).
	AccountStates(ctx context.Context, accountID string, types []string) (map[string]string, error)
}

// stateChange is the RFC 8620 §7.2 StateChange object.
type stateChange struct {
	Type    string                       `json:"@type"`
	Changed map[string]map[string]string `json:"changed"`
}

// pingPayload is the RFC 8620 §7.3 ping event payload.
type pingPayload struct {
	Interval int `json:"interval"`
}

const ssePollInterval = 5 * time.Second

// EventSourceHandler implements GET /eventsource (RFC 8620 §7.3). There's
// no true IMAP IDLE-backed push wired up (see README.md's design notes) -
// this polls AccountStates on a fixed cadence and pushes a "state" event
// whenever a subscribed type's token changes, which is functionally push
// (RFC 8620 doesn't mandate a maximum latency) but not low-latency.
func (s *Server) EventSourceHandler() http.HandlerFunc {
	return requireBasicAuth(s.Auth, func(w http.ResponseWriter, r *http.Request, username string) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeProblem(w, problem("serverFail", http.StatusInternalServerError, "streaming not supported"))
			return
		}

		types := parseSSETypes(r.URL.Query().Get("types"))
		closeAfterState := r.URL.Query().Get("closeafter") == "state"
		pingSeconds, _ := strconv.Atoi(r.URL.Query().Get("ping"))

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		// SSE is a long-lived stream. Tell nginx (and compatible reverse
		// proxies) to pass each flushed event straight through; otherwise a
		// client such as Sterna may wait for a ping that is sitting in a proxy
		// buffer and eventually report an unrelated request as a read timeout.
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		last, err := s.States.AccountStates(r.Context(), username, types)
		if err != nil {
			// Headers are already sent; report the failure as a comment
			// rather than breaking the stream format.
			fmt.Fprintf(w, ": error computing initial state: %v\n\n", err)
			flusher.Flush()
			return
		}
		writeSSEEvent(w, "state", stateChange{Type: "StateChange", Changed: map[string]map[string]string{username: last}})
		flusher.Flush()
		if closeAfterState {
			return
		}

		pollTicker := time.NewTicker(ssePollInterval)
		defer pollTicker.Stop()
		var sinceLastPing time.Duration

		for {
			select {
			case <-r.Context().Done():
				return
			case <-pollTicker.C:
				sinceLastPing += ssePollInterval
				if pingSeconds > 0 && sinceLastPing >= time.Duration(pingSeconds)*time.Second {
					writeSSEEvent(w, "ping", pingPayload{Interval: pingSeconds})
					flusher.Flush()
					sinceLastPing = 0
				}

				current, err := s.States.AccountStates(r.Context(), username, types)
				if err != nil {
					continue // transient poll failure - try again next tick
				}
				if statesEqual(last, current) {
					continue
				}
				last = current
				writeSSEEvent(w, "state", stateChange{Type: "StateChange", Changed: map[string]map[string]string{username: last}})
				flusher.Flush()
			}
		}
	})
}

func parseSSETypes(raw string) []string {
	if raw == "" || raw == "*" {
		return []string{"*"}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func statesEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func writeSSEEvent(w http.ResponseWriter, event string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
}
