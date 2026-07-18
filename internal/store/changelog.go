package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// RecordTransition logs one Foo/set mutation as a state-hash transition, so
// a later Foo/changes(sinceState) call can replay the deltas between two
// states it has seen, rather than only serving the trivial
// sinceState==current case. This only tracks mutations made through this
// server's own Foo/set - a concurrent change via another IMAP client is
// invisible to the log (Foo/get still reports it correctly since it always
// live-scans; only the changes-since-a-state delta can miss it).
func (s *Store) RecordTransition(ctx context.Context, account, entity, fromState, toState string, created, updated, destroyed []string) error {
	c, _ := json.Marshal(created)
	u, _ := json.Marshal(updated)
	d, _ := json.Marshal(destroyed)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO state_transitions (account, entity, from_state, to_state, created_ids, updated_ids, destroyed_ids)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		account, entity, fromState, toState, string(c), string(u), string(d))
	return err
}

// WalkChanges replays the transition chain starting at sinceState, up to
// maxChanges total changed ids, returning the accumulated delta. found is
// false if sinceState never appears as a transition's from_state - the
// caller should treat that as cannotCalculateChanges.
func (s *Store) WalkChanges(ctx context.Context, account, entity, sinceState string, maxChanges int) (created, updated, destroyed []string, newState string, hasMore bool, found bool, err error) {
	state := sinceState
	newState = sinceState
	total := 0

	for {
		row := s.db.QueryRowContext(ctx, `
SELECT to_state, created_ids, updated_ids, destroyed_ids FROM state_transitions
WHERE account = ? AND entity = ? AND from_state = ?
ORDER BY id ASC LIMIT 1`, account, entity, state)

		var toState, c, u, d string
		scanErr := row.Scan(&toState, &c, &u, &d)
		if errors.Is(scanErr, sql.ErrNoRows) {
			if state == sinceState {
				return nil, nil, nil, "", false, false, nil
			}
			return created, updated, destroyed, newState, false, true, nil
		}
		if scanErr != nil {
			return nil, nil, nil, "", false, false, scanErr
		}
		found = true

		var cIDs, uIDs, dIDs []string
		_ = json.Unmarshal([]byte(c), &cIDs)
		_ = json.Unmarshal([]byte(u), &uIDs)
		_ = json.Unmarshal([]byte(d), &dIDs)

		step := len(cIDs) + len(uIDs) + len(dIDs)
		if maxChanges > 0 && total+step > maxChanges {
			return created, updated, destroyed, newState, true, true, nil
		}
		total += step
		created = append(created, cIDs...)
		updated = append(updated, uIDs...)
		destroyed = append(destroyed, dIDs...)
		newState = toState
		state = toState
	}
}
