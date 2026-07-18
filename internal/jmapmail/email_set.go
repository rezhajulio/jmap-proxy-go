package jmapmail

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

type emailSetArgs struct {
	AccountID string                     `json:"accountId"`
	IfInState *string                    `json:"ifInState"`
	Create    map[string]json.RawMessage `json:"create"`
	Update    map[string]json.RawMessage `json:"update"`
	Destroy   []string                   `json:"destroy"`
}

func handleEmailSet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args emailSetArgs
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

	allEmails, byName, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	oldState := emailSetState(allEmails)
	if args.IfInState != nil && *args.IfInState != oldState {
		return nil, jmapserver.NewMethodError("stateMismatch", "ifInState does not match the current Email state")
	}

	byID := make(map[string]imapsync.Email, len(allEmails))
	for _, e := range allEmails {
		byID[encodeEmailID(e.MailboxName, e.UID)] = e
	}

	result := emailSetResult{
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
		msg, setErr := createOneEmail(conn, r, byName, raw)
		if setErr != nil {
			result.NotCreated[creationID] = *setErr
			continue
		}
		allEmails = append(allEmails, msg)
		byID[encodeEmailID(msg.MailboxName, msg.UID)] = msg
		result.Created[creationID] = emailWithThreadID(r, allEmails, msg, nil)
	}

	for id, raw := range args.Update {
		msg, ok := byID[id]
		if !ok {
			result.NotUpdated[id] = setError("notFound", "no such email")
			continue
		}
		if setErr := updateOneEmail(conn, r, byName, msg, raw); setErr != nil {
			result.NotUpdated[id] = *setErr
			continue
		}
		result.Updated[id] = nil
	}

	for _, id := range args.Destroy {
		msg, ok := byID[id]
		if !ok {
			result.NotDestroyed[id] = setError("notFound", "no such email")
			continue
		}
		if err := conn.ExpungeMessage(msg.MailboxName, msg.UID); err != nil {
			result.NotDestroyed[id] = setError("serverFail", err.Error())
			continue
		}
		result.Destroyed = append(result.Destroyed, id)
	}

	newEmails, _, err := loadAllEmails(ctx)
	if err != nil {
		return nil, err
	}
	result.NewState = emailSetState(newEmails)

	if result.NewState != oldState {
		var createdIDs, updatedIDs []string
		for _, v := range result.Created {
			if jm, ok := v.(Email); ok {
				createdIDs = append(createdIDs, jm.ID)
			}
		}
		for id := range result.Updated {
			updatedIDs = append(updatedIDs, id)
		}
		if s, serr := storeFromContext(ctx); serr == nil {
			_ = s.RecordTransition(context.Background(), ctx.AccountID, "email", oldState, result.NewState, createdIDs, updatedIDs, result.Destroyed)
		}
	}

	result.Created = nilIfEmptyMap(result.Created)
	result.Updated = nilIfEmptyMap(result.Updated)
	result.Destroyed = nilIfEmptySlice(result.Destroyed)
	result.NotCreated = nilIfEmptyMap(result.NotCreated)
	result.NotUpdated = nilIfEmptyMap(result.NotUpdated)
	result.NotDestroyed = nilIfEmptyMap(result.NotDestroyed)
	return result, nil
}

func createOneEmail(conn *imapsync.Conn, r *idResolver, byName map[string]imapsync.Mailbox, raw json.RawMessage) (imapsync.Email, *SetError) {
	var c emailCreate
	if err := json.Unmarshal(raw, &c); err != nil {
		e := invalidProperties(err.Error())
		return imapsync.Email{}, &e
	}

	mailboxNames, setErr := resolveMailboxIDs(r, byName, c.MailboxIDs)
	if setErr != nil {
		return imapsync.Email{}, setErr
	}

	content, err := buildMIME(c)
	if err != nil {
		e := invalidProperties(err.Error())
		return imapsync.Email{}, &e
	}

	return appendAndFetch(conn, mailboxNames, content, keywordsToFlags(c.Keywords), time.Now())
}

// updateOneEmail applies an RFC 8620 §5.3 patch object. Supported paths:
// "keywords" (full replace), "keywords/<kw>" (set/unset one keyword),
// "mailboxIds/<id>": true (add an extra mailbox - a best-effort copy, see
// appendAndFetch's doc comment). Removing the mailbox that IS this Email's
// own identity (via "mailboxIds" or "mailboxIds/<ownId>": null/false) is
// rejected: this implementation's per-copy Email model (see the package
// doc) has no way to keep the same id pointing at a moved message.
func updateOneEmail(conn *imapsync.Conn, r *idResolver, byName map[string]imapsync.Mailbox, msg imapsync.Email, raw json.RawMessage) *SetError {
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(raw, &patch); err != nil {
		e := invalidProperties(err.Error())
		return &e
	}

	ownID := r.mailboxID(msg.MailboxName)

	for path, value := range patch {
		switch {
		case path == "keywords":
			var kw map[string]bool
			if err := json.Unmarshal(value, &kw); err != nil {
				e := invalidProperties(err.Error(), "keywords")
				return &e
			}
			current := keywordsFromFlags(msg.Flags)
			for k := range current {
				if !kw[k] {
					if err := conn.SetFlags(msg.MailboxName, msg.UID, imap.StoreFlagsDel, []imap.Flag{keywordToFlag(k)}); err != nil {
						e := setError("serverFail", err.Error())
						return &e
					}
				}
			}
			for k, want := range kw {
				if want && !current[k] {
					if err := conn.SetFlags(msg.MailboxName, msg.UID, imap.StoreFlagsAdd, []imap.Flag{keywordToFlag(k)}); err != nil {
						e := setError("serverFail", err.Error())
						return &e
					}
				}
			}

		case strings.HasPrefix(path, "keywords/"):
			kw := strings.TrimPrefix(path, "keywords/")
			var set bool
			if string(value) != "null" {
				if err := json.Unmarshal(value, &set); err != nil {
					e := invalidProperties(err.Error(), path)
					return &e
				}
			}
			op := imap.StoreFlagsDel
			if set {
				op = imap.StoreFlagsAdd
			}
			if err := conn.SetFlags(msg.MailboxName, msg.UID, op, []imap.Flag{keywordToFlag(kw)}); err != nil {
				e := setError("serverFail", err.Error())
				return &e
			}

		case path == "mailboxIds":
			var ids map[string]bool
			if err := json.Unmarshal(value, &ids); err != nil {
				e := invalidProperties(err.Error(), "mailboxIds")
				return &e
			}
			if !ids[ownID] {
				e := invalidProperties("removing this email's own mailbox via mailboxIds is not supported; destroy and re-import into the new mailbox instead", "mailboxIds")
				return &e
			}
			for id, want := range ids {
				if want && id != ownID {
					if setErr := copyToExtraMailbox(conn, r, byName, msg, id); setErr != nil {
						return setErr
					}
				}
			}

		case strings.HasPrefix(path, "mailboxIds/"):
			id := strings.TrimPrefix(path, "mailboxIds/")
			var want bool
			if string(value) != "null" {
				if err := json.Unmarshal(value, &want); err != nil {
					e := invalidProperties(err.Error(), path)
					return &e
				}
			}
			if id == ownID && !want {
				e := invalidProperties("removing this email's own mailbox via mailboxIds is not supported; destroy and re-import into the new mailbox instead", path)
				return &e
			}
			if want && id != ownID {
				if setErr := copyToExtraMailbox(conn, r, byName, msg, id); setErr != nil {
					return setErr
				}
			}

		default:
			e := invalidProperties("unsupported or read-only property for Email/set update", path)
			return &e
		}
	}
	return nil
}

func copyToExtraMailbox(conn *imapsync.Conn, r *idResolver, byName map[string]imapsync.Mailbox, msg imapsync.Email, mailboxID string) *SetError {
	name, ok := r.mailboxName(mailboxID)
	if !ok {
		e := invalidProperties("invalid mailboxId "+mailboxID, "mailboxIds")
		return &e
	}
	if _, ok := byName[name]; !ok {
		e := setError("notFound", "mailboxId "+mailboxID+" does not reference an existing mailbox")
		return &e
	}
	if _, err := conn.CopyMessage(msg.MailboxName, msg.UID, name); err != nil {
		e := setError("serverFail", err.Error())
		return &e
	}
	return nil
}
