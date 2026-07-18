package jmapmail

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// RegisterMailboxMethods wires up Mailbox/get, Mailbox/query,
// Mailbox/queryChanges, Mailbox/changes, and Mailbox/set.
func RegisterMailboxMethods(r *jmapserver.Router) {
	r.Handle("Mailbox/get", handleMailboxGet)
	r.Handle("Mailbox/query", handleMailboxQuery)
	r.Handle("Mailbox/queryChanges", handleMailboxQueryChanges)
	r.Handle("Mailbox/changes", handleMailboxChanges)
	r.Handle("Mailbox/set", handleMailboxSet)
}

func loadMailboxes(ctx *jmapserver.CallContext) ([]imapsync.Mailbox, map[string]imapsync.Mailbox, error) {
	conn, err := connFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	mailboxes, err := conn.ListMailboxes()
	if err != nil {
		return nil, nil, fmt.Errorf("list mailboxes: %w", err)
	}
	byName := make(map[string]imapsync.Mailbox, len(mailboxes))
	for _, mb := range mailboxes {
		byName[mb.Name] = mb
	}
	return mailboxes, byName, nil
}

func handleMailboxGet(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args getArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	mailboxes, byName, err := loadMailboxes(ctx)
	if err != nil {
		return nil, err
	}
	r, err := resolverFromContext(ctx)
	if err != nil {
		return nil, err
	}

	jmapByID := make(map[string]Mailbox, len(mailboxes))
	for _, mb := range mailboxes {
		jm := fromIMAPMailbox(r, mb, byName)
		jmapByID[jm.ID] = jm
	}

	result := getResult{
		AccountID: ctx.AccountID,
		State:     mailboxSetState(mailboxes),
		List:      []any{},
		NotFound:  []string{},
	}

	var ids []string
	if args.IDs == nil {
		for id := range jmapByID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	} else {
		ids = dedupeIDs(*args.IDs)
	}

	for _, id := range ids {
		jm, ok := jmapByID[id]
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

type queryArgs struct {
	AccountID      string         `json:"accountId"`
	Filter         map[string]any `json:"filter"`
	Sort           []comparator   `json:"sort"`
	Position       int            `json:"position"`
	Anchor         *string        `json:"anchor"`
	AnchorOffset   int            `json:"anchorOffset"`
	Limit          *int           `json:"limit"`
	CalculateTotal bool           `json:"calculateTotal"`
}

type comparator struct {
	Property    string `json:"property"`
	IsAscending *bool  `json:"isAscending"`
}

func (c comparator) ascending() bool {
	return c.IsAscending == nil || *c.IsAscending
}

type queryResult struct {
	AccountID           string   `json:"accountId"`
	QueryState          string   `json:"queryState"`
	CanCalculateChanges bool     `json:"canCalculateChanges"`
	Position            int      `json:"position"`
	IDs                 []string `json:"ids"`
	Total               *int     `json:"total,omitempty"`
	Limit               *int     `json:"limit,omitempty"`
}

func matchesMailboxFilter(mb Mailbox, cond map[string]any) (bool, error) {
	for k, v := range cond {
		switch k {
		case "parentId":
			if v == nil {
				if mb.ParentID != nil {
					return false, nil
				}
				continue
			}
			s, _ := v.(string)
			if mb.ParentID == nil || *mb.ParentID != s {
				return false, nil
			}
		case "name":
			s, _ := v.(string)
			if !strings.Contains(strings.ToLower(mb.Name), strings.ToLower(s)) {
				return false, nil
			}
		case "role":
			s, _ := v.(string)
			if mb.Role == nil || *mb.Role != s {
				return false, nil
			}
		case "hasAnyRole":
			want, _ := v.(bool)
			has := mb.Role != nil
			if has != want {
				return false, nil
			}
		case "isSubscribed":
			want, _ := v.(bool)
			if mb.IsSubscribed != want {
				return false, nil
			}
		default:
			return false, fmt.Errorf("unsupported Mailbox/query filter condition %q", k)
		}
	}
	return true, nil
}

// mailboxFilteredSortedIDs computes the current Mailbox/query result (ids
// in order) for filter/sortSpec, plus the current Mailbox state. Shared by
// Mailbox/query and Mailbox/queryChanges.
func mailboxFilteredSortedIDs(ctx *jmapserver.CallContext, filter map[string]any, sortSpec []comparator) (ids []string, state string, err error) {
	for _, c := range sortSpec {
		if c.Property != "sortOrder" && c.Property != "name" {
			return nil, "", jmapserver.NewMethodError("unsupportedSort", "Mailbox/query only supports sorting by sortOrder and name, got "+c.Property)
		}
	}

	mailboxes, byName, err := loadMailboxes(ctx)
	if err != nil {
		return nil, "", err
	}
	r, err := resolverFromContext(ctx)
	if err != nil {
		return nil, "", err
	}

	var jmapList []Mailbox
	for _, mb := range mailboxes {
		jm := fromIMAPMailbox(r, mb, byName)
		ok, ferr := evalFilter(filter, func(cond map[string]any) (bool, error) {
			return matchesMailboxFilter(jm, cond)
		})
		if ferr != nil {
			return nil, "", jmapserver.NewMethodError("unsupportedFilter", ferr.Error())
		}
		if ok {
			jmapList = append(jmapList, jm)
		}
	}

	sort.SliceStable(jmapList, func(i, j int) bool {
		for _, c := range sortSpec {
			var less, greater bool
			switch c.Property {
			case "sortOrder":
				less = jmapList[i].SortOrder < jmapList[j].SortOrder
				greater = jmapList[i].SortOrder > jmapList[j].SortOrder
			case "name":
				less = jmapList[i].Name < jmapList[j].Name
				greater = jmapList[i].Name > jmapList[j].Name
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
		return jmapList[i].ID < jmapList[j].ID
	})

	ids = make([]string, len(jmapList))
	for i, jm := range jmapList {
		ids[i] = jm.ID
	}
	return ids, mailboxSetState(mailboxes), nil
}

func handleMailboxQuery(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args queryArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}

	ids, state, err := mailboxFilteredSortedIDs(ctx, args.Filter, args.Sort)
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

func handleMailboxQueryChanges(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args queryChangesArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.SinceQueryState == "" {
		return nil, jmapserver.NewMethodError("invalidArguments", "sinceQueryState is required")
	}

	ids, state, err := mailboxFilteredSortedIDs(ctx, args.Filter, args.Sort)
	if err != nil {
		return nil, err
	}
	return computeQueryChanges(ctx, "mailbox", args, state, ids)
}

type changesArgs struct {
	AccountID  string `json:"accountId"`
	SinceState string `json:"sinceState"`
	MaxChanges *int   `json:"maxChanges"`
}

type changesResult struct {
	AccountID      string   `json:"accountId"`
	OldState       string   `json:"oldState"`
	NewState       string   `json:"newState"`
	HasMoreChanges bool     `json:"hasMoreChanges"`
	Created        []string `json:"created"`
	Updated        []string `json:"updated"`
	Destroyed      []string `json:"destroyed"`
}

// handleMailboxChanges serves the trivial sinceState==current case
// directly, and otherwise replays the change log built up by Mailbox/set
// (see internal/store/changelog.go). A sinceState this server never
// transitioned through - e.g. from before this process started, or from a
// change made by a different IMAP client - can't be served and returns
// cannotCalculateChanges per RFC 8620 §5.2.
func handleMailboxChanges(ctx *jmapserver.CallContext, rawArgs json.RawMessage) (any, error) {
	var args changesArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, jmapserver.NewMethodError("invalidArguments", err.Error())
	}
	if args.SinceState == "" {
		return nil, jmapserver.NewMethodError("invalidArguments", "sinceState is required")
	}

	mailboxes, _, err := loadMailboxes(ctx)
	if err != nil {
		return nil, err
	}
	current := mailboxSetState(mailboxes)

	if args.SinceState != current {
		return handleChangesFromLog(ctx, args, current, "mailbox")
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

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
