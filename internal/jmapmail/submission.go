package jmapmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

// EmailSender submits a raw RFC 5322 message via the account's SMTP
// backend. Implemented in cmd/jmap-proxy-go, where the account's SMTP
// config and decrypted password are available; jmapmail only sees this
// narrow interface, the same pattern as jmapserver.BlobBackend.
type EmailSender interface {
	Send(ctx context.Context, accountID, mailFrom string, rcptTo []string, raw []byte) error
}

// EmailSubmission is the RFC 8621 §7.4 EmailSubmission object.
type EmailSubmission struct {
	ID             string         `json:"id"`
	IdentityID     string         `json:"identityId"`
	EmailID        string         `json:"emailId"`
	ThreadID       string         `json:"threadId"`
	Envelope       *Envelope      `json:"envelope"`
	SendAt         string         `json:"sendAt"`
	UndoStatus     string         `json:"undoStatus"`
	DeliveryStatus map[string]any `json:"deliveryStatus"`
	DSNBlobIDs     []string       `json:"dsnBlobIds"`
	MDNBlobIDs     []string       `json:"mdnBlobIds"`
}

// Envelope is the RFC 8621 §7.4 / RFC 8620 Envelope object.
type Envelope struct {
	MailFrom EnvelopeAddress   `json:"mailFrom"`
	RcptTo   []EnvelopeAddress `json:"rcptTo"`
}

type EnvelopeAddress struct {
	Email      string         `json:"email"`
	Parameters map[string]any `json:"parameters"`
}

func RegisterEmailSubmissionMethods(r *jmapserver.Router) {
	r.Handle("EmailSubmission/get", handleEmailSubmissionGet)
	r.Handle("EmailSubmission/set", handleEmailSubmissionSet)
	r.Handle("EmailSubmission/changes", handleEmailSubmissionChanges)
}

// ComputeSubmissionState returns the current EmailSubmission state token
// for account, for use outside a jmapserver.CallContext (e.g. the SSE
// endpoint's poll loop).
func ComputeSubmissionState(s *store.Store, account string) (string, error) {
	subs, err := s.ListSubmissions(context.Background(), account)
	if err != nil {
		return "", err
	}
	return submissionSetState(subs), nil
}

func submissionSetState(subs []store.Submission) string {
	ids := make([]string, len(subs))
	for i, s := range subs {
		ids[i] = s.ID
	}
	sort.Strings(ids)
	h := sha256.New()
	for _, id := range ids {
		fmt.Fprintf(h, "%s\x00", id)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func fromStoredSubmission(sub store.Submission) EmailSubmission {
	rcpt := make([]EnvelopeAddress, len(sub.RcptTo))
	for i, addr := range sub.RcptTo {
		rcpt[i] = EnvelopeAddress{Email: addr}
	}
	return EmailSubmission{
		ID:         sub.ID,
		IdentityID: sub.IdentityID,
		EmailID:    sub.EmailID,
		ThreadID:   sub.ThreadID,
		Envelope: &Envelope{
			MailFrom: EnvelopeAddress{Email: sub.MailFrom},
			RcptTo:   rcpt,
		},
		SendAt:         sub.SendAt.UTC().Format(time.RFC3339),
		UndoStatus:     sub.UndoStatus,
		DeliveryStatus: nil,
		DSNBlobIDs:     []string{},
		MDNBlobIDs:     []string{},
	}
}

func handleEmailSubmissionGet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args getArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	s, err := storeFromContext(ctx)
	if err != nil {
		return nil, err
	}

	all, err := s.ListSubmissions(context.Background(), ctx.AccountID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.Submission, len(all))
	for _, sub := range all {
		byID[sub.ID] = sub
	}

	result := getResult{
		AccountID: ctx.AccountID,
		State:     submissionSetState(all),
		List:      []any{},
		NotFound:  []string{},
	}

	var ids []string
	if args.IDs == nil {
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	} else {
		ids = dedupeIDs(*args.IDs)
	}

	for _, id := range ids {
		sub, ok := byID[id]
		if !ok {
			result.NotFound = append(result.NotFound, id)
			continue
		}
		filtered, err := applyProperties(fromStoredSubmission(sub), args.Properties)
		if err != nil {
			return nil, err
		}
		result.List = append(result.List, filtered)
	}
	return result, nil
}

func handleEmailSubmissionChanges(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args changesArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.SinceState == "" {
		return nil, jmapserver.NewMethodError("invalidArguments", "sinceState is required")
	}
	s, err := storeFromContext(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.ListSubmissions(context.Background(), ctx.AccountID)
	if err != nil {
		return nil, err
	}
	current := submissionSetState(all)

	if args.SinceState != current {
		return handleChangesFromLog(ctx, args, current, "submission")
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

type emailSubmissionSetArgs struct {
	AccountID             string                     `json:"accountId"`
	IfInState             *string                    `json:"ifInState"`
	Create                map[string]json.RawMessage `json:"create"`
	Update                map[string]json.RawMessage `json:"update"`
	Destroy               []string                   `json:"destroy"`
	OnSuccessUpdateEmail  map[string]json.RawMessage `json:"onSuccessUpdateEmail"`
	OnSuccessDestroyEmail []string                   `json:"onSuccessDestroyEmail"`
}

type emailSubmissionCreate struct {
	EmailID    string    `json:"emailId"`
	IdentityID string    `json:"identityId"`
	Envelope   *Envelope `json:"envelope"`
}

func handleEmailSubmissionSet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args emailSubmissionSetArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	conn, err := connFromContext(ctx)
	if err != nil {
		return nil, err
	}
	s, err := storeFromContext(ctx)
	if err != nil {
		return nil, err
	}
	sender, err := senderFromContext(ctx)
	if err != nil {
		return nil, err
	}
	r, err := resolverFromContext(ctx)
	if err != nil {
		return nil, err
	}

	allSubs, err := s.ListSubmissions(context.Background(), ctx.AccountID)
	if err != nil {
		return nil, err
	}
	oldState := submissionSetState(allSubs)
	if args.IfInState != nil && *args.IfInState != oldState {
		return nil, jmapserver.NewMethodError("stateMismatch", "ifInState does not match the current EmailSubmission state")
	}

	allEmails, byName, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	byEmailID := make(map[string]imapsync.Email, len(allEmails))
	for _, e := range allEmails {
		byEmailID[encodeEmailID(e.MailboxName, e.UID)] = e
	}

	identity := syntheticIdentity(ctx.AccountID)

	result := struct {
		AccountID    string              `json:"accountId"`
		OldState     string              `json:"oldState"`
		NewState     string              `json:"newState"`
		Created      map[string]any      `json:"created"`
		Updated      map[string]any      `json:"updated"`
		Destroyed    []string            `json:"destroyed"`
		NotCreated   map[string]SetError `json:"notCreated"`
		NotUpdated   map[string]SetError `json:"notUpdated"`
		NotDestroyed map[string]SetError `json:"notDestroyed"`
	}{
		AccountID:    ctx.AccountID,
		OldState:     oldState,
		Created:      map[string]any{},
		Updated:      map[string]any{},
		Destroyed:    []string{},
		NotCreated:   map[string]SetError{},
		NotUpdated:   map[string]SetError{},
		NotDestroyed: map[string]SetError{},
	}

	for creationID, raw := range args.Create {
		msg, sub, setErr := createOneSubmission(conn, s, sender, identity, byEmailID, ctx.AccountID, raw)
		if setErr != nil {
			result.NotCreated[creationID] = *setErr
			continue
		}
		result.Created[creationID] = fromStoredSubmission(sub)

		if patch, ok := args.OnSuccessUpdateEmail[creationID]; ok {
			_ = updateOneEmail(conn, r, byName, msg, patch)
		}
		if containsString(args.OnSuccessDestroyEmail, creationID) {
			_ = conn.ExpungeMessage(msg.MailboxName, msg.UID)
		}
	}

	for id := range args.Update {
		result.NotUpdated[id] = invalidProperties("EmailSubmission update is not supported in this implementation (no delayed send to cancel)")
	}

	for _, id := range args.Destroy {
		if _, err := s.GetSubmission(context.Background(), ctx.AccountID, id); err != nil {
			result.NotDestroyed[id] = setError("notFound", "no such submission")
			continue
		}
		if err := s.DeleteSubmission(context.Background(), ctx.AccountID, id); err != nil {
			result.NotDestroyed[id] = setError("serverFail", err.Error())
			continue
		}
		result.Destroyed = append(result.Destroyed, id)
	}

	newSubs, err := s.ListSubmissions(context.Background(), ctx.AccountID)
	if err != nil {
		return nil, err
	}
	result.NewState = submissionSetState(newSubs)

	if result.NewState != oldState {
		var createdIDs []string
		for _, v := range result.Created {
			if es, ok := v.(EmailSubmission); ok {
				createdIDs = append(createdIDs, es.ID)
			}
		}
		_ = s.RecordTransition(context.Background(), ctx.AccountID, "submission", oldState, result.NewState, createdIDs, nil, result.Destroyed)
	}

	result.Created = nilIfEmptyMap(result.Created)
	result.Updated = nilIfEmptyMap(result.Updated)
	result.Destroyed = nilIfEmptySlice(result.Destroyed)
	result.NotCreated = nilIfEmptyMap(result.NotCreated)
	result.NotUpdated = nilIfEmptyMap(result.NotUpdated)
	result.NotDestroyed = nilIfEmptyMap(result.NotDestroyed)
	return result, nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func createOneSubmission(conn *imapsync.Conn, s *store.Store, sender EmailSender, identity Identity, byEmailID map[string]imapsync.Email, accountID string, raw json.RawMessage) (imapsync.Email, store.Submission, *SetError) {
	var c emailSubmissionCreate
	if err := json.Unmarshal(raw, &c); err != nil {
		e := invalidProperties(err.Error())
		return imapsync.Email{}, store.Submission{}, &e
	}
	if c.IdentityID != identity.ID {
		e := setError("notFound", "no such identity: "+c.IdentityID)
		return imapsync.Email{}, store.Submission{}, &e
	}
	msg, ok := byEmailID[c.EmailID]
	if !ok {
		e := setError("notFound", "no such email: "+c.EmailID)
		return imapsync.Email{}, store.Submission{}, &e
	}

	mailFrom, rcptTo := envelopeFor(c.Envelope, identity, msg.Envelope)
	if mailFrom == "" {
		e := invalidProperties("could not determine an envelope mailFrom address", "envelope")
		return imapsync.Email{}, store.Submission{}, &e
	}
	if len(rcptTo) == 0 {
		e := invalidProperties("could not determine any envelope rcptTo addresses", "envelope")
		return imapsync.Email{}, store.Submission{}, &e
	}

	raw822, err := conn.FetchRaw(msg.MailboxName, msg.UID)
	if err != nil {
		e := setError("serverFail", "fetch message content: "+err.Error())
		return imapsync.Email{}, store.Submission{}, &e
	}

	if err := sender.Send(context.Background(), accountID, mailFrom, rcptTo, raw822); err != nil {
		e := setError("serverFail", "SMTP submission failed: "+err.Error())
		return imapsync.Email{}, store.Submission{}, &e
	}

	id, err := store.NewSubmissionID()
	if err != nil {
		e := setError("serverFail", err.Error())
		return imapsync.Email{}, store.Submission{}, &e
	}
	threadID := ""
	if msg.Envelope != nil {
		threadID = msg.Envelope.MessageID
	}
	sub := store.Submission{
		ID:         id,
		EmailID:    c.EmailID,
		IdentityID: c.IdentityID,
		ThreadID:   threadID,
		MailFrom:   mailFrom,
		RcptTo:     rcptTo,
		SendAt:     time.Now().UTC(),
		UndoStatus: "final",
	}
	if err := s.CreateSubmission(context.Background(), accountID, sub); err != nil {
		e := setError("serverFail", "sent but failed to record the submission: "+err.Error())
		return imapsync.Email{}, store.Submission{}, &e
	}

	return msg, sub, nil
}

// envelopeFor returns the SMTP envelope to use: the client-supplied one if
// given, otherwise derived from the Email's own From/To/Cc/Bcc headers per
// RFC 8621 §7.4.
func envelopeFor(given *Envelope, identity Identity, env *imap.Envelope) (mailFrom string, rcptTo []string) {
	if given != nil {
		mailFrom = given.MailFrom.Email
		for _, a := range given.RcptTo {
			rcptTo = append(rcptTo, a.Email)
		}
		return mailFrom, rcptTo
	}

	mailFrom = identity.Email
	if env == nil {
		return mailFrom, nil
	}
	seen := map[string]bool{}
	addAll := func(addrs []imap.Address) {
		for _, a := range addrs {
			email := a.Mailbox + "@" + a.Host
			if !seen[email] {
				seen[email] = true
				rcptTo = append(rcptTo, email)
			}
		}
	}
	addAll(env.To)
	addAll(env.Cc)
	addAll(env.Bcc)
	return mailFrom, rcptTo
}
