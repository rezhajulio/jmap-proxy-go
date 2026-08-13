package jmapmail

import (
	"encoding/json"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

type emailCopyArgs struct {
	FromAccountID            string                     `json:"fromAccountId"`
	IfFromInState            *string                    `json:"ifFromInState"`
	AccountID                string                     `json:"accountId"`
	IfInState                *string                    `json:"ifInState"`
	Create                   map[string]json.RawMessage `json:"create"`
	OnSuccessDestroyOriginal bool                       `json:"onSuccessDestroyOriginal"`
	DestroyFromIfInState     *string                    `json:"destroyFromIfInState"`
}

type emailCopyEntry struct {
	ID         string          `json:"id"`
	MailboxIDs map[string]bool `json:"mailboxIds"`
	Keywords   map[string]bool `json:"keywords"`
}

type emailCopyResult struct {
	FromAccountID string              `json:"fromAccountId"`
	AccountID     string              `json:"accountId"`
	Created       map[string]any      `json:"created"`
	NotCreated    map[string]SetError `json:"notCreated"`
}

// handleEmailCopy implements RFC 8620 §5.4 / RFC 8621 §4.6 for the
// single-account case (there's no multi-tenant support - see README.md's
// Non-goals - so fromAccountId must equal accountId).
func handleEmailCopy(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args emailCopyArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.FromAccountID != ctx.AccountID {
		return nil, jmapserver.NewMethodError("accountNotFound", "fromAccountId must equal accountId; this server has no multi-account support")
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
	state := emailSetState(allEmails)
	if args.IfFromInState != nil && *args.IfFromInState != state {
		return nil, jmapserver.NewMethodError("stateMismatch", "ifFromInState does not match the current Email state")
	}
	if args.IfInState != nil && *args.IfInState != state {
		return nil, jmapserver.NewMethodError("stateMismatch", "ifInState does not match the current Email state")
	}

	byID := make(map[string]imapsync.Email, len(allEmails))
	for _, e := range allEmails {
		byID[encodeEmailID(e.MailboxName, e.UID)] = e
	}

	result := emailCopyResult{
		FromAccountID: ctx.AccountID,
		AccountID:     ctx.AccountID,
		Created:       map[string]any{},
		NotCreated:    map[string]SetError{},
	}

	for creationID, raw := range args.Create {
		msg, setErr := copyOneEmail(conn, r, byName, byID, raw, args.OnSuccessDestroyOriginal)
		if setErr != nil {
			result.NotCreated[creationID] = *setErr
			continue
		}
		allEmails = append(allEmails, msg)
		result.Created[creationID] = emailWithThreadID(r, allEmails, msg, nil)
	}

	result.Created = nilIfEmptyMap(result.Created)
	result.NotCreated = nilIfEmptyMap(result.NotCreated)
	return result, nil
}

func copyOneEmail(conn *imapsync.Conn, r *idResolver, byName map[string]imapsync.Mailbox, byID map[string]imapsync.Email, raw json.RawMessage, destroyOriginal bool) (imapsync.Email, *SetError) {
	var entry emailCopyEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		e := invalidProperties(err.Error())
		return imapsync.Email{}, &e
	}
	src, ok := byID[entry.ID]
	if !ok {
		e := setError("notFound", "no such email in the source account: "+entry.ID)
		return imapsync.Email{}, &e
	}

	destNames, setErr := resolveMailboxIDs(r, byName, entry.MailboxIDs)
	if setErr != nil {
		return imapsync.Email{}, setErr
	}

	newUID, err := conn.CopyMessage(src.MailboxName, src.UID, destNames[0])
	if err != nil {
		e := setError("serverFail", err.Error())
		return imapsync.Email{}, &e
	}
	if newUID == 0 {
		e := setError("serverFail", "IMAP server did not report the copied message's UID (no UIDPLUS/IMAP4rev2 support)")
		return imapsync.Email{}, &e
	}
	for _, extra := range destNames[1:] {
		_, _ = conn.CopyMessage(destNames[0], newUID, extra)
	}

	if entry.Keywords != nil {
		current := keywordsFromFlags(src.Flags)
		for k := range current {
			if !entry.Keywords[k] {
				_ = conn.SetFlags(destNames[0], newUID, imap.StoreFlagsDel, []imap.Flag{keywordToFlag(k)})
			}
		}
		for k, want := range entry.Keywords {
			if want && !current[k] {
				_ = conn.SetFlags(destNames[0], newUID, imap.StoreFlagsAdd, []imap.Flag{keywordToFlag(k)})
			}
		}
	}

	fetched, err := conn.FetchEnvelopes(destNames[0], []uint32{newUID}, true)
	if err != nil || len(fetched) == 0 {
		e := setError("serverFail", "copied but failed to re-fetch the new message")
		return imapsync.Email{}, &e
	}

	if destroyOriginal {
		_ = conn.ExpungeMessage(src.MailboxName, src.UID)
	}

	return fetched[0], nil
}
