package jmapmail

import (
	"encoding/json"

	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// Identity is the RFC 8621 §6.1 Identity object. This implementation
// exposes exactly one identity per account, matching its IMAP/SMTP login
// address - there is no separate identity-management concept in a bare
// IMAP+SMTP backend.
type Identity struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Email         string         `json:"email"`
	ReplyTo       []EmailAddress `json:"replyTo"`
	BCC           []EmailAddress `json:"bcc"`
	TextSignature string         `json:"textSignature"`
	HTMLSignature string         `json:"htmlSignature"`
	MayDelete     bool           `json:"mayDelete"`
}

func identityID(accountEmail string) string {
	return encodeID("identity:" + accountEmail)
}

func syntheticIdentity(accountEmail string) Identity {
	return Identity{
		ID:    identityID(accountEmail),
		Name:  accountEmail,
		Email: accountEmail,
	}
}

func RegisterIdentityMethods(r *jmapserver.Router) {
	r.Handle("Identity/get", handleIdentityGet)
}

func handleIdentityGet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args getArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	identity := syntheticIdentity(ctx.AccountID)
	result := getResult{
		AccountID: ctx.AccountID,
		State:     "1",
		List:      []any{},
		NotFound:  []string{},
	}

	ids := []string{identity.ID}
	if args.IDs != nil {
		ids = dedupeIDs(*args.IDs)
	}
	for _, id := range ids {
		if id != identity.ID {
			result.NotFound = append(result.NotFound, id)
			continue
		}
		filtered, err := applyProperties(identity, args.Properties)
		if err != nil {
			return nil, err
		}
		result.List = append(result.List, filtered)
	}
	return result, nil
}
