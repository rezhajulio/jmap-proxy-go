package jmapmail

import (
	"sort"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

// threadGraph groups messages into threads by transitive Message-ID /
// In-Reply-To connectivity (a simplified version of RFC 8621 §3's
// threading, using only the two headers ENVELOPE already gives us for
// free rather than a full References-header walk).
//
// TODO(follow-up): this recomputes the whole account's message graph on
// every call because there's no persistent index yet (see internal/store
// doc comment and the totalThreads TODO in mailbox.go) - fine at hundreds
// to low thousands of messages, not at scale.
type threadGraph struct {
	parent map[string]string
}

func newThreadGraph() *threadGraph {
	return &threadGraph{parent: map[string]string{}}
}

func (g *threadGraph) find(x string) string {
	if _, ok := g.parent[x]; !ok {
		g.parent[x] = x
		return x
	}
	if g.parent[x] != x {
		g.parent[x] = g.find(g.parent[x])
	}
	return g.parent[x]
}

func (g *threadGraph) union(a, b string) {
	ra, rb := g.find(a), g.find(b)
	if ra == rb {
		return
	}
	// Deterministic root choice so the same graph always yields the same
	// roots regardless of union order.
	if rb < ra {
		ra, rb = rb, ra
	}
	g.parent[rb] = ra
}

// buildThreadGraph unions every message's own Message-ID with each id it
// references via In-Reply-To.
func buildThreadGraph(emails []imapsync.Email) *threadGraph {
	g := newThreadGraph()
	for _, e := range emails {
		if e.Envelope == nil || e.Envelope.MessageID == "" {
			continue
		}
		g.find(e.Envelope.MessageID) // ensure it's registered even with no edges
		for _, ref := range e.Envelope.InReplyTo {
			if ref != "" {
				g.union(e.Envelope.MessageID, ref)
			}
		}
	}
	return g
}

// threadIDFor returns the stable JMAP thread id for a message. Messages
// with no usable Message-ID (malformed mail) get a singleton thread keyed
// by their own Email id.
func threadIDFor(g *threadGraph, messageID, fallbackEmailID string) string {
	if messageID == "" {
		return encodeID("thread-singleton:" + fallbackEmailID)
	}
	return encodeID("thread:" + g.find(messageID))
}

// threadEmailIDs returns, in ascending receivedAt order, the ids of every
// email in emails whose thread id (per g) matches threadID.
func threadEmailIDs(g *threadGraph, emails []imapsync.Email, threadID string) []string {
	type entry struct {
		id string
		at int64
	}
	var matches []entry
	for _, e := range emails {
		messageID := ""
		if e.Envelope != nil {
			messageID = e.Envelope.MessageID
		}
		emailID := encodeEmailID(e.MailboxName, e.UID)
		if threadIDFor(g, messageID, emailID) == threadID {
			matches = append(matches, entry{id: emailID, at: e.InternalDate.Unix()})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].at < matches[j].at })
	ids := make([]string, len(matches))
	for i, m := range matches {
		ids[i] = m.id
	}
	return ids
}
