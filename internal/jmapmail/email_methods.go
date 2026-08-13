package jmapmail

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// maxObjectsInGet mirrors the value advertised in the Core capability
// (see internal/jmapserver.BuildSession) - a Foo/get with ids:null must be
// rejected once the account has more objects than this.
const maxObjectsInGet = 500

// RegisterEmailMethods wires up Email/get, Email/query, Email/changes,
// Email/set, Email/import, and Thread/get.
func RegisterEmailMethods(r *jmapserver.Router) {
	r.Handle("Email/get", handleEmailGet)
	r.Handle("Email/query", handleEmailQuery)
	r.Handle("Email/queryChanges", handleEmailQueryChanges)
	r.Handle("Email/changes", handleEmailChanges)
	r.Handle("Email/set", handleEmailSet)
	r.Handle("Email/import", handleEmailImport)
	r.Handle("Email/copy", handleEmailCopy)
	r.Handle("Thread/get", handleThreadGet)
}

// loadAllEmails fetches envelope-only metadata (no body content, no
// BODYSTRUCTURE) for every message in every mailbox. See thread.go's
// threadGraph doc comment for why this account-wide scan happens on every
// call. BODYSTRUCTURE is deliberately skipped: a real IMAP server has to
// parse each message's full MIME tree to answer it, which dominates the
// cost of scanning hundreds of messages at once and isn't needed for id
// lookup, thread grouping, or state hashing - the only things this
// account-wide scan is for. The one caller that needs BODYSTRUCTURE-derived
// HasAttachment (Email/query's "hasAttachment" filter) uses
// loadAllEmailsWithAttachmentInfo instead.
func loadAllEmails(ctx *jmapserver.CallContext) ([]imapsync.Email, map[string]imapsync.Mailbox, error) {
	return loadAllEmailsFromContext(ctx, false)
}

// loadAllEmailsWithAttachmentInfo is loadAllEmails plus BODYSTRUCTURE and
// HasAttachment, for Email/query's "hasAttachment" filter.
func loadAllEmailsWithAttachmentInfo(ctx *jmapserver.CallContext) ([]imapsync.Email, map[string]imapsync.Mailbox, error) {
	return loadAllEmailsFromContext(ctx, true)
}

func loadAllEmailsFromContext(ctx *jmapserver.CallContext, withBodyStructure bool) ([]imapsync.Email, map[string]imapsync.Mailbox, error) {
	conn, err := connFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	// Use the CONDSTORE-aware cached path when a store is attached (see
	// internal/jmapmail/email_cache.go); a full rescan is still correct
	// without one, just slower on large mailboxes.
	if s, serr := storeFromContext(ctx); serr == nil {
		return loadAllEmailsWithConnCached(conn, s, ctx.AccountID, withBodyStructure)
	}
	return loadAllEmailsWithConn(conn, withBodyStructure)
}

// loadAllEmailsWithConn is loadAllEmails' conn-only core, reusable by
// callers with no jmapserver.CallContext (e.g. the SSE endpoint's
// background poll loop - see ComputeEmailState).
func loadAllEmailsWithConn(conn *imapsync.Conn, withBodyStructure bool) ([]imapsync.Email, map[string]imapsync.Mailbox, error) {
	mailboxes, err := conn.ListMailboxes()
	if err != nil {
		return nil, nil, fmt.Errorf("list mailboxes: %w", err)
	}
	byName := make(map[string]imapsync.Mailbox, len(mailboxes))
	for _, mb := range mailboxes {
		byName[mb.Name] = mb
	}

	var all []imapsync.Email
	for _, mb := range mailboxes {
		uids, err := conn.SearchUIDs(mb.Name, &imap.SearchCriteria{})
		if err != nil {
			return nil, nil, fmt.Errorf("search %q: %w", mb.Name, err)
		}
		envs, err := conn.FetchEnvelopes(mb.Name, uids, withBodyStructure)
		if err != nil {
			return nil, nil, fmt.Errorf("fetch envelopes %q: %w", mb.Name, err)
		}
		all = append(all, envs...)
	}
	return all, byName, nil
}

func handleEmailGet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args getArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	conn, err := connFromContext(ctx)
	if err != nil {
		return nil, err
	}
	r, err := resolverFromContext(ctx)
	if err != nil {
		return nil, err
	}

	allEmails, _, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	graph := buildThreadGraph(allEmails)

	byID := make(map[string]imapsync.Email, len(allEmails))
	for _, e := range allEmails {
		byID[encodeEmailID(e.MailboxName, e.UID)] = e
	}

	var ids []string
	if args.IDs == nil {
		if len(allEmails) > maxObjectsInGet {
			return nil, jmapserver.NewMethodError("requestTooLarge", fmt.Sprintf("account has %d emails, more than maxObjectsInGet (%d); pass explicit ids", len(allEmails), maxObjectsInGet))
		}
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	} else {
		ids = dedupeIDs(*args.IDs)
	}

	result := getResult{
		AccountID: ctx.AccountID,
		State:     emailSetState(allEmails),
		List:      []any{},
		NotFound:  []string{},
	}

	for _, id := range ids {
		msg, ok := byID[id]
		if !ok {
			result.NotFound = append(result.NotFound, id)
			continue
		}
		var text *imapsync.TextParts
		if needsBodyContent(args.Properties) {
			t, err := conn.FetchTextParts(msg.MailboxName, msg.UID, msg.BodyStructure)
			if err != nil {
				return nil, fmt.Errorf("fetch body for %s: %w", id, err)
			}
			text = &t
		}
		messageID := ""
		if msg.Envelope != nil {
			messageID = msg.Envelope.MessageID
		}
		jm := fromIMAPEmail(r, msg, threadIDFor(graph, messageID, id), text)
		filtered, err := applyProperties(jm, args.Properties)
		if err != nil {
			return nil, err
		}
		result.List = append(result.List, filtered)
	}

	return result, nil
}

type emailQueryArgs struct {
	AccountID      string         `json:"accountId"`
	Filter         map[string]any `json:"filter"`
	Sort           []comparator   `json:"sort"`
	Position       int            `json:"position"`
	Anchor         *string        `json:"anchor"`
	AnchorOffset   int            `json:"anchorOffset"`
	Limit          *int           `json:"limit"`
	CalculateTotal bool           `json:"calculateTotal"`
}

func matchesEmailFilter(jm Email, msg imapsync.Email, cond map[string]any) (bool, error) {
	for k, v := range cond {
		switch k {
		case "inMailbox":
			s, _ := v.(string)
			if !jm.MailboxIDs[s] {
				return false, nil
			}
		case "inMailboxOtherThan":
			list, _ := v.([]any)
			for _, item := range list {
				s, _ := item.(string)
				if jm.MailboxIDs[s] {
					return false, nil
				}
			}
		case "hasKeyword":
			s, _ := v.(string)
			if !jm.Keywords[s] {
				return false, nil
			}
		case "notKeyword":
			s, _ := v.(string)
			if jm.Keywords[s] {
				return false, nil
			}
		case "hasAttachment":
			want, _ := v.(bool)
			if msg.HasAttachment != want {
				return false, nil
			}
		case "before":
			s, _ := v.(string)
			if !(jm.ReceivedAt < s) {
				return false, nil
			}
		case "after":
			s, _ := v.(string)
			if !(jm.ReceivedAt >= s) {
				return false, nil
			}
		case "minSize":
			n, _ := v.(float64)
			if float64(jm.Size) < n {
				return false, nil
			}
		case "maxSize":
			n, _ := v.(float64)
			if float64(jm.Size) > n {
				return false, nil
			}
		case "subject":
			s, _ := v.(string)
			if jm.Subject == nil || !strings.Contains(strings.ToLower(*jm.Subject), strings.ToLower(s)) {
				return false, nil
			}
		case "from":
			s, _ := v.(string)
			if !anyAddressContains(jm.From, s) {
				return false, nil
			}
		case "to":
			s, _ := v.(string)
			if !anyAddressContains(jm.To, s) {
				return false, nil
			}
		case "cc":
			s, _ := v.(string)
			if !anyAddressContains(jm.CC, s) {
				return false, nil
			}
		case "text":
			s, _ := v.(string)
			s = strings.ToLower(s)
			subj := ""
			if jm.Subject != nil {
				subj = strings.ToLower(*jm.Subject)
			}
			if !strings.Contains(subj, s) && !anyAddressContains(jm.From, s) && !anyAddressContains(jm.To, s) {
				return false, nil
			}
		default:
			return false, fmt.Errorf("unsupported Email/query filter condition %q", k)
		}
	}
	return true, nil
}

func anyAddressContains(addrs []EmailAddress, needle string) bool {
	needle = strings.ToLower(needle)
	for _, a := range addrs {
		if strings.Contains(strings.ToLower(a.Email), needle) {
			return true
		}
		if a.Name != nil && strings.Contains(strings.ToLower(*a.Name), needle) {
			return true
		}
	}
	return false
}

// emailFilteredSortedIDs computes the current Email/query result (ids in
// order) for filter/sortSpec, plus the current Email state. Shared by
// Email/query and Email/queryChanges.
func emailFilteredSortedIDs(ctx *jmapserver.CallContext, filter map[string]any, sortSpec []comparator) (ids []string, state string, err error) {
	for _, c := range sortSpec {
		if c.Property != "receivedAt" && c.Property != "size" && c.Property != "subject" {
			return nil, "", jmapserver.NewMethodError("unsupportedSort", "Email/query only supports sorting by receivedAt, size, and subject, got "+c.Property)
		}
	}

	allEmails, _, err := loadAllEmailsWithAttachmentInfo(ctx)
	if err != nil {
		return nil, "", err
	}
	resolver, err := resolverFromContext(ctx)
	if err != nil {
		return nil, "", err
	}
	graph := buildThreadGraph(allEmails)

	type candidate struct {
		jm  Email
		msg imapsync.Email
	}
	var candidates []candidate
	for _, msg := range allEmails {
		messageID := ""
		if msg.Envelope != nil {
			messageID = msg.Envelope.MessageID
		}
		id := encodeEmailID(msg.MailboxName, msg.UID)
		jm := fromIMAPEmail(resolver, msg, threadIDFor(graph, messageID, id), nil)
		ok, ferr := evalFilter(filter, func(cond map[string]any) (bool, error) {
			return matchesEmailFilter(jm, msg, cond)
		})
		if ferr != nil {
			return nil, "", jmapserver.NewMethodError("unsupportedFilter", ferr.Error())
		}
		if ok {
			candidates = append(candidates, candidate{jm: jm, msg: msg})
		}
	}

	sortProps := sortSpec
	if len(sortProps) == 0 {
		desc := false
		sortProps = []comparator{{Property: "receivedAt", IsAscending: &desc}}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		for _, c := range sortProps {
			var less, greater bool
			switch c.Property {
			case "receivedAt":
				less = candidates[i].jm.ReceivedAt < candidates[j].jm.ReceivedAt
				greater = candidates[i].jm.ReceivedAt > candidates[j].jm.ReceivedAt
			case "size":
				less = candidates[i].jm.Size < candidates[j].jm.Size
				greater = candidates[i].jm.Size > candidates[j].jm.Size
			case "subject":
				si, sj := "", ""
				if candidates[i].jm.Subject != nil {
					si = *candidates[i].jm.Subject
				}
				if candidates[j].jm.Subject != nil {
					sj = *candidates[j].jm.Subject
				}
				less = si < sj
				greater = si > sj
			}
			if !c.ascending() {
				less, greater = greater, less
			}
			if less {
				return true
			}
			if greater {
				return false
			}
		}
		return candidates[i].jm.ID < candidates[j].jm.ID
	})

	ids = make([]string, len(candidates))
	for i, c := range candidates {
		ids[i] = c.jm.ID
	}
	return ids, emailSetState(allEmails), nil
}

func handleEmailQuery(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args emailQueryArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	ids, state, err := emailFilteredSortedIDs(ctx, args.Filter, args.Sort)
	if err != nil {
		return nil, err
	}

	position, page, err := paginateIDs(ids, args.Position, args.Anchor, args.AnchorOffset, args.Limit)
	if err != nil {
		return nil, err
	}

	_, storeErr := storeFromContext(ctx)
	result := queryResult{
		AccountID:           ctx.AccountID,
		QueryState:          state,
		CanCalculateChanges: storeErr == nil,
		Position:            position,
		IDs:                 page,
		Limit:               args.Limit,
	}
	if args.CalculateTotal {
		total := len(ids)
		result.Total = &total
	}
	return result, nil
}

func handleEmailQueryChanges(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args queryChangesArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.SinceQueryState == "" {
		return nil, jmapserver.NewMethodError("invalidArguments", "sinceQueryState is required")
	}

	ids, state, err := emailFilteredSortedIDs(ctx, args.Filter, args.Sort)
	if err != nil {
		return nil, err
	}
	return computeQueryChanges(ctx, "email", args, state, ids)
}

func handleEmailChanges(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args changesArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.SinceState == "" {
		return nil, jmapserver.NewMethodError("invalidArguments", "sinceState is required")
	}

	allEmails, _, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	current := emailSetState(allEmails)

	if args.SinceState != current {
		return handleChangesFromLog(ctx, args, current, "email")
	}

	return changesResult{
		AccountID:      ctx.AccountID,
		OldState:       args.SinceState,
		NewState:       current,
		HasMoreChanges: false,
		Created:        []string{},
		Updated:        []string{},
		Destroyed:      []string{},
	}, nil
}

type thread struct {
	ID       string   `json:"id"`
	EmailIDs []string `json:"emailIds"`
}

func handleThreadGet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args getArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.IDs == nil {
		return nil, jmapserver.NewMethodError("invalidArguments", "Thread/get requires an explicit ids list")
	}

	allEmails, _, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	graph := buildThreadGraph(allEmails)

	result := getResult{
		AccountID: ctx.AccountID,
		State:     emailSetState(allEmails),
		List:      []any{},
		NotFound:  []string{},
	}
	for _, id := range dedupeIDs(*args.IDs) {
		emailIDs := threadEmailIDs(graph, allEmails, id)
		if len(emailIDs) == 0 {
			result.NotFound = append(result.NotFound, id)
			continue
		}
		result.List = append(result.List, thread{ID: id, EmailIDs: emailIDs})
	}
	return result, nil
}
