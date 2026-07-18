package jmapmail

import (
	"context"
	"encoding/json"
	"time"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

type emailImportArgs struct {
	AccountID string                     `json:"accountId"`
	IfInState *string                    `json:"ifInState"`
	Emails    map[string]json.RawMessage `json:"emails"`
}

type emailImportEntry struct {
	BlobID     string          `json:"blobId"`
	MailboxIDs map[string]bool `json:"mailboxIds"`
	Keywords   map[string]bool `json:"keywords"`
	ReceivedAt *string         `json:"receivedAt"`
}

type emailSetResult struct {
	AccountID    string              `json:"accountId"`
	OldState     string              `json:"oldState"`
	NewState     string              `json:"newState"`
	Created      map[string]any      `json:"created"`
	Updated      map[string]any      `json:"updated"`
	Destroyed    []string            `json:"destroyed"`
	NotCreated   map[string]SetError `json:"notCreated"`
	NotUpdated   map[string]SetError `json:"notUpdated"`
	NotDestroyed map[string]SetError `json:"notDestroyed"`
}

func handleEmailImport(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args emailImportArgs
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
	r, err := resolverFromContext(ctx)
	if err != nil {
		return nil, err
	}

	allEmails, byName, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	oldState := emailSetState(allEmails)
	if args.IfInState != nil && *args.IfInState != oldState {
		return nil, jmapserver.NewMethodError("stateMismatch", "ifInState does not match the current Email state")
	}

	result := emailSetResult{
		AccountID:  ctx.AccountID,
		OldState:   oldState,
		Created:    map[string]any{},
		NotCreated: map[string]SetError{},
	}

	for creationID, raw := range args.Emails {
		msg, setErr := importOneEmail(conn, r, s, ctx.AccountID, byName, raw)
		if setErr != nil {
			result.NotCreated[creationID] = *setErr
			continue
		}
		allEmails = append(allEmails, msg)
		result.Created[creationID] = emailWithThreadID(r, allEmails, msg, nil)
	}

	result.NewState = emailSetState(allEmails)
	result.Created = nilIfEmptyMap(result.Created)
	result.NotCreated = nilIfEmptyMap(result.NotCreated)
	return result, nil
}

func importOneEmail(conn *imapsync.Conn, r *idResolver, s *store.Store, accountID string, byName map[string]imapsync.Mailbox, raw json.RawMessage) (imapsync.Email, *SetError) {
	var entry emailImportEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		e := invalidProperties(err.Error())
		return imapsync.Email{}, &e
	}
	if entry.BlobID == "" {
		e := invalidProperties("blobId is required", "blobId")
		return imapsync.Email{}, &e
	}

	mailboxNames, setErr := resolveMailboxIDs(r, byName, entry.MailboxIDs)
	if setErr != nil {
		return imapsync.Email{}, setErr
	}

	content, _, found, err := resolveBlob(context.Background(), s, conn, accountID, entry.BlobID)
	if err != nil {
		e := setError("serverFail", err.Error())
		return imapsync.Email{}, &e
	}
	if !found {
		e := setError("blobNotFound", "no such blob: "+entry.BlobID)
		return imapsync.Email{}, &e
	}

	receivedAt := time.Now().UTC()
	if entry.ReceivedAt != nil {
		t, perr := time.Parse(time.RFC3339, *entry.ReceivedAt)
		if perr != nil {
			e := invalidProperties("receivedAt must be an RFC 3339 timestamp", "receivedAt")
			return imapsync.Email{}, &e
		}
		receivedAt = t
	}

	return appendAndFetch(conn, mailboxNames, content, keywordsToFlags(entry.Keywords), receivedAt)
}
