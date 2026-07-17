package jmapmail

import "encoding/json"

// getArgs is the RFC 8620 §5.1 Foo/get request.
type getArgs struct {
	AccountID  string    `json:"accountId"`
	IDs        *[]string `json:"ids"`
	Properties *[]string `json:"properties"`
}

// getResult is the RFC 8620 §5.1 Foo/get response.
type getResult struct {
	AccountID string   `json:"accountId"`
	State     string   `json:"state"`
	List      []any    `json:"list"`
	NotFound  []string `json:"notFound"`
}

// dedupeIDs preserves order but drops repeats, so a client that (accidentally
// or not) requests the same id twice gets exactly one entry in "list" -
// matching RFC 8620 §5.1's implicit idempotency (a Foo/get is a lookup, not
// a template that replays per requested slot).
func dedupeIDs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// applyProperties restricts obj (already JSON-marshalable) to the given
// property names, always keeping "id". A nil properties list means "all
// properties" per RFC 8620 §5.1.
func applyProperties(obj any, properties *[]string) (any, error) {
	if properties == nil {
		return obj, nil
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var full map[string]any
	if err := json.Unmarshal(raw, &full); err != nil {
		return nil, err
	}
	filtered := map[string]any{"id": full["id"]}
	for _, p := range *properties {
		if v, ok := full[p]; ok {
			filtered[p] = v
		}
	}
	return filtered, nil
}
