package jmapmail

import (
	"context"

	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// queryChangesArgs is the RFC 8620 §5.6 Foo/queryChanges request.
type queryChangesArgs struct {
	AccountID       string         `json:"accountId"`
	Filter          map[string]any `json:"filter"`
	Sort            []comparator   `json:"sort"`
	SinceQueryState string         `json:"sinceQueryState"`
	MaxChanges      *int           `json:"maxChanges"`
	UpToID          *string        `json:"upToId"`
	CalculateTotal  bool           `json:"calculateTotal"`
}

type addedItem struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
}

// queryChangesResult is the RFC 8620 §5.6 Foo/queryChanges response.
type queryChangesResult struct {
	AccountID     string      `json:"accountId"`
	OldQueryState string      `json:"oldQueryState"`
	NewQueryState string      `json:"newQueryState"`
	Total         *int        `json:"total,omitempty"`
	Removed       []string    `json:"removed"`
	Added         []addedItem `json:"added"`
}

// computeQueryChanges implements RFC 8620 §5.6 for an entity whose
// "state"/"queryState" tokens are exactly the ones tracked by
// internal/store's change log (true for both Mailbox and Email here - see
// mailboxSetState/emailSetState). Since there's no persisted snapshot of
// what the *ordering* of a previous query result looked like, this uses
// the conservative strategy the RFC explicitly sanctions for servers in
// that position (§5.6): every object that changed (created, updated, or
// destroyed) since sinceQueryState is reported as "removed"; any of those
// that are still (or newly) present in the current result are also
// reported as "added" at their current index. A client applying both
// unconditionally ends up with the correct current result, at the cost of
// occasionally re-adding an id that didn't actually move.
func computeQueryChanges(ctx *jmapserver.CallContext, entity string, args queryChangesArgs, current string, currentIDs []string) (any, error) {
	if args.SinceQueryState == current {
		result := queryChangesResult{
			AccountID:     ctx.AccountID,
			OldQueryState: current,
			NewQueryState: current,
			Removed:       []string{},
			Added:         []addedItem{},
		}
		if args.CalculateTotal {
			total := len(currentIDs)
			result.Total = &total
		}
		return result, nil
	}

	s, err := storeFromContext(ctx)
	if err != nil {
		return nil, jmapserver.NewMethodError("cannotCalculateChanges", "no change history available for this sinceQueryState")
	}
	created, updated, destroyed, _, _, found, err := s.WalkChanges(context.Background(), ctx.AccountID, entity, args.SinceQueryState, 0)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, jmapserver.NewMethodError("cannotCalculateChanges", "no change history available for this sinceQueryState")
	}

	changed := map[string]bool{}
	for _, id := range created {
		changed[id] = true
	}
	for _, id := range updated {
		changed[id] = true
	}
	for _, id := range destroyed {
		changed[id] = true
	}
	if args.MaxChanges != nil && len(changed) > *args.MaxChanges {
		return nil, jmapserver.NewMethodError("tooManyChanges", "more objects changed than maxChanges allows")
	}

	currentIndex := make(map[string]int, len(currentIDs))
	for i, id := range currentIDs {
		currentIndex[id] = i
	}

	upToIndex := len(currentIDs)
	if args.UpToID != nil {
		if idx, ok := currentIndex[*args.UpToID]; ok {
			upToIndex = idx + 1
		}
	}

	removed := []string{}
	added := []addedItem{}
	for id := range changed {
		idx, ok := currentIndex[id]
		if !ok {
			removed = append(removed, id)
			continue
		}
		if idx < upToIndex {
			added = append(added, addedItem{ID: id, Index: idx})
		} else {
			removed = append(removed, id)
		}
	}

	result := queryChangesResult{
		AccountID:     ctx.AccountID,
		OldQueryState: args.SinceQueryState,
		NewQueryState: current,
		Removed:       removed,
		Added:         added,
	}
	if args.CalculateTotal {
		total := len(currentIDs)
		result.Total = &total
	}
	return result, nil
}
