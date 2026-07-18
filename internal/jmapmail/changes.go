package jmapmail

import (
	"context"
	"fmt"

	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
)

// handleChangesFromLog replays the change log built up by Mailbox/set or
// Email/set (see internal/store/changelog.go) for a sinceState that isn't
// the current state. A sinceState this server never transitioned through -
// from before this process started, or from a change made by a different
// IMAP client - can't be served and returns cannotCalculateChanges per
// RFC 8620 §5.2.
func handleChangesFromLog(ctx *jmapserver.CallContext, args changesArgs, current, entity string) (any, error) {
	s, err := storeFromContext(ctx)
	if err != nil {
		return nil, jmapserver.NewMethodError("cannotCalculateChanges", "no change history available for this sinceState")
	}

	maxChanges := 0
	if args.MaxChanges != nil {
		maxChanges = *args.MaxChanges
	}
	created, updated, destroyed, newState, hasMore, found, err := s.WalkChanges(context.Background(), ctx.AccountID, entity, args.SinceState, maxChanges)
	if err != nil {
		return nil, fmt.Errorf("walk %s change log: %w", entity, err)
	}
	if !found {
		return nil, jmapserver.NewMethodError("cannotCalculateChanges", "no change history available for this sinceState")
	}
	if !hasMore {
		newState = current
	}

	return changesResult{
		AccountID:      ctx.AccountID,
		OldState:       args.SinceState,
		NewState:       newState,
		HasMoreChanges: hasMore,
		Created:        nonNil(created),
		Updated:        nonNil(updated),
		Destroyed:      nonNil(destroyed),
	}, nil
}
