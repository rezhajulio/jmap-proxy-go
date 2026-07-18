package jmapmail

import (
	"encoding/json"
	"strconv"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// Quota is the RFC 9425 §2 Quota object.
type Quota struct {
	ID           string   `json:"id"`
	ResourceType string   `json:"resourceType"`
	Used         int64    `json:"used"`
	HardLimit    int64    `json:"hardLimit"`
	WarnLimit    *int64   `json:"warnLimit"`
	SoftLimit    *int64   `json:"softLimit"`
	Scope        string   `json:"scope"`
	Name         string   `json:"name"`
	Description  *string  `json:"description"`
	Types        []string `json:"types"`
}

func RegisterQuotaMethods(r *jmapserver.Router) {
	r.Handle("Quota/get", handleQuotaGet)
}

// quotaStorageUnit is RFC 9208 §5's STORAGE resource unit (1024 octets);
// RFC 9425's "octets" resourceType is a byte count, so IMAP STORAGE
// usage/limits need scaling.
const quotaStorageUnit = 1024

// fromIMAPQuota converts one IMAP QUOTA entry (RFC 9208) into its RFC 9425
// JMAP Quota representation.
func fromIMAPQuota(q imapsync.Quota) Quota {
	resourceType := "count"
	used, limit := q.Usage, q.Limit
	switch q.ResourceType {
	case "STORAGE":
		resourceType = "octets"
		used *= quotaStorageUnit
		limit *= quotaStorageUnit
	case "MESSAGE":
		resourceType = "count"
	default:
		resourceType = q.ResourceType
	}
	return Quota{
		ID:           encodeID("quota:" + q.Root + ":" + q.ResourceType),
		ResourceType: resourceType,
		Used:         used,
		HardLimit:    limit,
		Scope:        "account",
		Name:         q.Root,
		Types:        []string{"Mail"},
	}
}

func handleQuotaGet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args getArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	conn, err := connFromContext(ctx)
	if err != nil {
		return nil, err
	}
	imapQuotas, err := conn.GetQuotaRoots("INBOX")
	if err != nil {
		return nil, jmapserver.NewMethodError("serverFail", err.Error())
	}

	byID := make(map[string]Quota, len(imapQuotas))
	for _, q := range imapQuotas {
		jm := fromIMAPQuota(q)
		byID[jm.ID] = jm
	}

	result := getResult{
		AccountID: ctx.AccountID,
		State:     quotaSetState(imapQuotas),
		List:      []any{},
		NotFound:  []string{},
	}

	var ids []string
	if args.IDs == nil {
		for id := range byID {
			ids = append(ids, id)
		}
	} else {
		ids = dedupeIDs(*args.IDs)
	}

	for _, id := range ids {
		jm, ok := byID[id]
		if !ok {
			result.NotFound = append(result.NotFound, id)
			continue
		}
		filtered, err := applyProperties(jm, args.Properties)
		if err != nil {
			return nil, err
		}
		result.List = append(result.List, filtered)
	}
	return result, nil
}

func quotaSetState(quotas []imapsync.Quota) string {
	// Usage changes on essentially every mutation already tracked by
	// mailboxSetState/emailSetState; a cheap sum is enough to invalidate
	// caches without a separate hash pass.
	var sum int64
	for _, q := range quotas {
		sum += q.Usage
	}
	return strconv.FormatInt(sum, 10)
}
