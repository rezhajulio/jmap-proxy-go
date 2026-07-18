package jmapmail

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

type mailboxSetArgs struct {
	AccountID             string                     `json:"accountId"`
	IfInState             *string                    `json:"ifInState"`
	Create                map[string]json.RawMessage `json:"create"`
	Update                map[string]json.RawMessage `json:"update"`
	Destroy               []string                   `json:"destroy"`
	OnDestroyRemoveEmails bool                       `json:"onDestroyRemoveEmails"`
}

type mailboxSetResult struct {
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

type mailboxCreate struct {
	Name         string  `json:"name"`
	ParentID     *string `json:"parentId"`
	Role         *string `json:"role"`
	SortOrder    *int    `json:"sortOrder"`
	IsSubscribed *bool   `json:"isSubscribed"`
}

func mailboxDelimiter(mailboxes []imapsync.Mailbox) rune {
	for _, mb := range mailboxes {
		if mb.Delim != 0 {
			return mb.Delim
		}
	}
	return '/'
}

func handleMailboxSet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args mailboxSetArgs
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
	mailboxes, byName, err := loadMailboxes(ctx)
	if err != nil {
		return nil, err
	}
	oldState := mailboxSetState(mailboxes)
	if args.IfInState != nil && *args.IfInState != oldState {
		return nil, jmapserver.NewMethodError("stateMismatch", "ifInState does not match the current Mailbox state")
	}
	delim := mailboxDelimiter(mailboxes)

	result := mailboxSetResult{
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
		id, setErr := createMailbox(conn, r, delim, byName, raw)
		if setErr != nil {
			result.NotCreated[creationID] = *setErr
			continue
		}
		result.Created[creationID] = map[string]string{"id": id}
	}

	for id, raw := range args.Update {
		mb, ok := lookupMailboxByID(r, byName, id)
		if !ok {
			result.NotUpdated[id] = setError("notFound", "no such mailbox")
			continue
		}
		if setErr := updateMailbox(conn, r, delim, byName, mb, raw); setErr != nil {
			result.NotUpdated[id] = *setErr
			continue
		}
		result.Updated[id] = nil
	}

	for _, id := range args.Destroy {
		mb, ok := lookupMailboxByID(r, byName, id)
		if !ok {
			result.NotDestroyed[id] = setError("notFound", "no such mailbox")
			continue
		}
		if setErr := destroyMailbox(conn, byName, mb, args.OnDestroyRemoveEmails); setErr != nil {
			result.NotDestroyed[id] = *setErr
			continue
		}
		result.Destroyed = append(result.Destroyed, id)
	}

	newMailboxes, _, err := loadMailboxes(ctx)
	if err != nil {
		return nil, err
	}
	result.NewState = mailboxSetState(newMailboxes)

	if result.NewState != oldState {
		var createdIDs, updatedIDs []string
		for _, v := range result.Created {
			createdIDs = append(createdIDs, v.(map[string]string)["id"])
		}
		for id := range result.Updated {
			updatedIDs = append(updatedIDs, id)
		}
		// Best-effort: if this fails, Mailbox/changes just won't be able to
		// serve this particular state transition later (falls back to
		// cannotCalculateChanges) - it doesn't affect this response.
		if s, serr := storeFromContext(ctx); serr == nil {
			_ = s.RecordTransition(context.Background(), ctx.AccountID, "mailbox", oldState, result.NewState, createdIDs, updatedIDs, result.Destroyed)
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

func lookupMailboxByID(r *idResolver, byName map[string]imapsync.Mailbox, id string) (imapsync.Mailbox, bool) {
	name, ok := r.mailboxName(id)
	if !ok {
		return imapsync.Mailbox{}, false
	}
	mb, ok := byName[name]
	return mb, ok
}

func createMailbox(conn *imapsync.Conn, r *idResolver, delim rune, byName map[string]imapsync.Mailbox, raw json.RawMessage) (string, *SetError) {
	var c mailboxCreate
	if err := json.Unmarshal(raw, &c); err != nil {
		e := invalidProperties(err.Error())
		return "", &e
	}
	if c.Name == "" || strings.ContainsRune(c.Name, delim) {
		e := invalidProperties("name must be non-empty and must not contain the mailbox hierarchy delimiter", "name")
		return "", &e
	}
	if c.Role != nil && *c.Role == "inbox" {
		e := invalidProperties("role \"inbox\" cannot be assigned; there is exactly one INBOX", "role")
		return "", &e
	}

	fullName := c.Name
	if c.ParentID != nil {
		parentName, ok := r.mailboxName(*c.ParentID)
		if !ok {
			e := setError("notFound", "parentId does not reference an existing mailbox")
			return "", &e
		}
		if _, ok := byName[parentName]; !ok {
			e := setError("notFound", "parentId does not reference an existing mailbox")
			return "", &e
		}
		fullName = parentName + string(delim) + c.Name
	}
	if _, exists := byName[fullName]; exists {
		e := invalidProperties("a mailbox with this name already exists at this location", "name")
		return "", &e
	}

	var specialUse []imap.MailboxAttr
	if c.Role != nil {
		if attr, ok := imapsync.RoleToSpecialUse(*c.Role); ok {
			specialUse = []imap.MailboxAttr{attr}
		}
	}
	if err := conn.CreateMailbox(fullName, specialUse); err != nil {
		e := setError("serverFail", err.Error())
		return "", &e
	}

	subscribed := c.IsSubscribed == nil || *c.IsSubscribed
	if subscribed {
		if err := conn.SetSubscribed(fullName, true); err != nil {
			e := setError("serverFail", "created but failed to subscribe: "+err.Error())
			return "", &e
		}
	}

	return r.mailboxID(fullName), nil
}

func updateMailbox(conn *imapsync.Conn, r *idResolver, delim rune, byName map[string]imapsync.Mailbox, mb imapsync.Mailbox, raw json.RawMessage) *SetError {
	var patch struct {
		Name         *string `json:"name"`
		ParentID     *string `json:"parentId"`
		Role         *string `json:"role"`
		SortOrder    *int    `json:"sortOrder"`
		IsSubscribed *bool   `json:"isSubscribed"`
	}
	if err := json.Unmarshal(raw, &patch); err != nil {
		e := invalidProperties(err.Error())
		return &e
	}

	current := fromIMAPMailbox(r, mb, byName)

	if patch.Role != nil && (current.Role == nil || *current.Role != *patch.Role) {
		e := invalidProperties("role cannot be changed on an existing mailbox in this implementation", "role")
		return &e
	}
	if patch.SortOrder != nil && *patch.SortOrder != current.SortOrder {
		e := invalidProperties("sortOrder cannot be changed in this implementation (derived from role)", "sortOrder")
		return &e
	}

	newLeaf := leafDisplayName(mb)
	if patch.Name != nil {
		if *patch.Name == "" || strings.ContainsRune(*patch.Name, delim) {
			e := invalidProperties("name must be non-empty and must not contain the mailbox hierarchy delimiter", "name")
			return &e
		}
		newLeaf = *patch.Name
	}

	newParent := mb.ParentName
	if patch.ParentID != nil {
		parentName, ok := r.mailboxName(*patch.ParentID)
		if !ok {
			e := setError("notFound", "parentId does not reference an existing mailbox")
			return &e
		}
		if _, ok := byName[parentName]; !ok {
			e := setError("notFound", "parentId does not reference an existing mailbox")
			return &e
		}
		newParent = parentName
	}

	newFullName := newLeaf
	if newParent != "" {
		newFullName = newParent + string(delim) + newLeaf
	}
	if newFullName != mb.Name {
		if _, exists := byName[newFullName]; exists {
			e := invalidProperties("a mailbox with this name already exists at this location", "name")
			return &e
		}
		if err := conn.RenameMailbox(mb.Name, newFullName); err != nil {
			e := setError("serverFail", err.Error())
			return &e
		}
		// Preserve this Mailbox's id across the rename (see
		// internal/store/mailbox_ids.go's doc comment) - best-effort, same
		// reasoning as RecordTransition above.
		_ = r.store.RenameMailboxID(context.Background(), r.account, mb.Name, newFullName)
	}

	if patch.IsSubscribed != nil && *patch.IsSubscribed != mb.Subscribed {
		if err := conn.SetSubscribed(newFullName, *patch.IsSubscribed); err != nil {
			e := setError("serverFail", err.Error())
			return &e
		}
	}

	return nil
}

func destroyMailbox(conn *imapsync.Conn, byName map[string]imapsync.Mailbox, mb imapsync.Mailbox, onDestroyRemoveEmails bool) *SetError {
	if mb.Role == "inbox" {
		e := setError("forbidden", "the INBOX cannot be destroyed")
		return &e
	}
	for _, other := range byName {
		if other.ParentName == mb.Name {
			e := setError("mailboxHasChild", "this mailbox has child mailboxes; destroy them first")
			return &e
		}
	}
	if mb.TotalEmails > 0 && !onDestroyRemoveEmails {
		e := setError("mailboxHasEmail", "this mailbox is not empty; pass onDestroyRemoveEmails to force")
		return &e
	}

	_ = conn.SetSubscribed(mb.Name, false) // best-effort
	if err := conn.DeleteMailbox(mb.Name); err != nil {
		e := setError("serverFail", err.Error())
		return &e
	}
	return nil
}
