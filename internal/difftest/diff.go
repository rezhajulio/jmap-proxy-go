package difftest

import (
	"fmt"
	"sort"
)

// Difference is one structural mismatch found between the reference and
// candidate responses.
type Difference struct {
	Path      string
	Reference any
	Candidate any
	Reason    string
}

func (d Difference) String() string {
	return fmt.Sprintf("%s: %s (reference=%#v, candidate=%#v)", d.Path, d.Reason, d.Reference, d.Candidate)
}

// idCorrespondence tracks the bijection between reference-minted and
// candidate-minted opaque IDs discovered while walking a response pair, so
// that e.g. Mailbox/get's "id" and a later Email/query filter's mailboxId
// are checked for consistent identity rather than literal equality.
type idCorrespondence struct {
	refToCand map[string]string
	candToRef map[string]string
}

func newIDCorrespondence() *idCorrespondence {
	return &idCorrespondence{refToCand: map[string]string{}, candToRef: map[string]string{}}
}

// link records that refID and candID denote "the same" logical object. It
// returns false if that contradicts a previously recorded binding for
// either side.
func (c *idCorrespondence) link(refID, candID string) bool {
	if existing, ok := c.refToCand[refID]; ok {
		if existing != candID {
			return false
		}
	} else {
		c.refToCand[refID] = candID
	}
	if existing, ok := c.candToRef[candID]; ok {
		if existing != refID {
			return false
		}
	} else {
		c.candToRef[candID] = refID
	}
	return true
}

// Diff structurally compares a reference and candidate JMAP response
// (already decoded via encoding/json into map[string]any / []any / string /
// float64 / bool / nil), applying the normalization rules from
// README.md's "Normalization before diff" section. path is the root path
// label used in reported differences (e.g. the case file name).
func Diff(path string, reference, candidate any) []Difference {
	ids := newIDCorrespondence()
	return compare(path, reference, candidate, ids)
}

func compare(path string, ref, cand any, ids *idCorrespondence) []Difference {
	if ref == nil && cand == nil {
		return nil
	}
	if ref == nil || cand == nil {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "one side is null"}}
	}

	switch r := ref.(type) {
	case map[string]any:
		c, ok := cand.(map[string]any)
		if !ok {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "type mismatch: object vs " + typeName(cand)}}
		}
		return compareObject(path, r, c, ids)
	case []any:
		c, ok := cand.([]any)
		if !ok {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "type mismatch: array vs " + typeName(cand)}}
		}
		return compareArray(path, r, c, ids)
	case string:
		c, ok := cand.(string)
		if !ok {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "type mismatch: string vs " + typeName(cand)}}
		}
		if r != c {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "string mismatch"}}
		}
		return nil
	default:
		if fmt.Sprint(ref) != fmt.Sprint(cand) {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "value mismatch"}}
		}
		return nil
	}
}

func typeName(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "bool"
	case float64:
		return "number"
	case nil:
		return "null"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func compareObject(path string, ref, cand map[string]any, ids *idCorrespondence) []Difference {
	var diffs []Difference

	keys := map[string]bool{}
	for k := range ref {
		keys[k] = true
	}
	for k := range cand {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	for _, k := range sorted {
		rv, rok := ref[k]
		cv, cok := cand[k]
		fieldPath := path + "." + k
		if !rok {
			diffs = append(diffs, Difference{Path: fieldPath, Reference: nil, Candidate: cv, Reason: "field only in candidate"})
			continue
		}
		if !cok {
			diffs = append(diffs, Difference{Path: fieldPath, Reference: rv, Candidate: nil, Reason: "field only in reference"})
			continue
		}

		switch {
		case stateKeys[k]:
			diffs = append(diffs, compareState(fieldPath, rv, cv)...)
		case timestampKeys[k]:
			diffs = append(diffs, compareTimestamp(fieldPath, rv, cv)...)
		case messageIDKeys[k]:
			diffs = append(diffs, compareMessageID(fieldPath, rv, cv)...)
		case idKeys[k]:
			diffs = append(diffs, compareIDField(fieldPath, rv, cv, ids)...)
		case k == "createdIds":
			diffs = append(diffs, compareCreatedIDs(fieldPath, rv, cv, ids)...)
		default:
			diffs = append(diffs, compare(fieldPath, rv, cv, ids)...)
		}
	}
	return diffs
}

func compareArray(path string, ref, cand []any, ids *idCorrespondence) []Difference {
	if len(ref) != len(cand) {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: fmt.Sprintf("array length mismatch: %d vs %d", len(ref), len(cand))}}
	}
	var diffs []Difference
	for i := range ref {
		diffs = append(diffs, compare(fmt.Sprintf("%s[%d]", path, i), ref[i], cand[i], ids)...)
	}
	return diffs
}

// compareState checks presence and non-emptiness only - two independent
// server implementations have no guaranteed relationship between their
// opaque state tokens.
func compareState(path string, ref, cand any) []Difference {
	rs, rok := ref.(string)
	cs, cok := cand.(string)
	if !rok || !cok {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "state token must be a string"}}
	}
	if rs == "" || cs == "" {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "state token must be non-empty"}}
	}
	return nil
}

// compareTimestamp checks both sides parse as RFC 3339 and fall within
// MaxClockSkew of each other, per README.md's normalization rules.
func compareTimestamp(path string, ref, cand any) []Difference {
	rs, rok := ref.(string)
	cs, cok := cand.(string)
	if !rok || !cok {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "timestamp must be a string"}}
	}
	rt, err := parseTimestamp(rs)
	if err != nil {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "reference timestamp not RFC3339: " + err.Error()}}
	}
	ct, err := parseTimestamp(cs)
	if err != nil {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "candidate timestamp not RFC3339: " + err.Error()}}
	}
	skew := rt.Sub(ct)
	if skew < 0 {
		skew = -skew
	}
	if skew > MaxClockSkew {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: fmt.Sprintf("timestamp skew %s exceeds max %s", skew, MaxClockSkew)}}
	}
	return nil
}

// compareMessageID masks the server-specific hostname before comparing.
func compareMessageID(path string, ref, cand any) []Difference {
	rl, rok := ref.([]any)
	cl, cok := cand.([]any)
	if !rok || !cok {
		return compare(path, ref, cand, newIDCorrespondence())
	}
	if len(rl) != len(cl) {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: fmt.Sprintf("messageId length mismatch: %d vs %d", len(rl), len(cl))}}
	}
	var diffs []Difference
	for i := range rl {
		rs, _ := rl[i].(string)
		cs, _ := cl[i].(string)
		if maskMessageIDHost(rs) != maskMessageIDHost(cs) {
			diffs = append(diffs, Difference{Path: fmt.Sprintf("%s[%d]", path, i), Reference: rs, Candidate: cs, Reason: "Message-ID mismatch (host masked)"})
		}
	}
	return diffs
}

// compareIDField handles the three shapes opaque IDs appear in: a bare
// string, an array of strings ("ids"), or a set encoded as object keys
// ("mailboxIds": {id: true}).
func compareIDField(path string, ref, cand any, ids *idCorrespondence) []Difference {
	switch r := ref.(type) {
	case string:
		c, ok := cand.(string)
		if !ok {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "type mismatch: string id vs " + typeName(cand)}}
		}
		if !ids.link(r, c) {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "id mapping inconsistent with an earlier occurrence"}}
		}
		return nil
	case []any:
		c, ok := cand.([]any)
		if !ok {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "type mismatch: id array vs " + typeName(cand)}}
		}
		if len(r) != len(c) {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: fmt.Sprintf("id array length mismatch: %d vs %d", len(r), len(c))}}
		}
		var diffs []Difference
		for i := range r {
			diffs = append(diffs, compareIDField(fmt.Sprintf("%s[%d]", path, i), r[i], c[i], ids)...)
		}
		return diffs
	case map[string]any:
		c, ok := cand.(map[string]any)
		if !ok {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "type mismatch: id set vs " + typeName(cand)}}
		}
		return compareIDKeyedMap(path, r, c, ids)
	case nil:
		if cand != nil {
			return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: "one side is null"}}
		}
		return nil
	default:
		return compare(path, ref, cand, ids)
	}
}

// compareCreatedIDs compares RFC 8620 §3.4's top-level "createdIds": a map
// of client-chosen creationId (compared literally - both sides process the
// same request, so the key sets must match exactly) to the server-assigned
// id (opaque, compared via idCorrespondence like any other id).
func compareCreatedIDs(path string, ref, cand any, ids *idCorrespondence) []Difference {
	r, rok := ref.(map[string]any)
	c, cok := cand.(map[string]any)
	if !rok || !cok {
		return compare(path, ref, cand, ids)
	}
	var diffs []Difference
	keys := map[string]bool{}
	for k := range r {
		keys[k] = true
	}
	for k := range c {
		keys[k] = true
	}
	for k := range keys {
		rv, rok := r[k]
		cv, cok := c[k]
		if !rok || !cok {
			diffs = append(diffs, Difference{Path: path + "." + k, Reference: rv, Candidate: cv, Reason: "creationId present on only one side"})
			continue
		}
		diffs = append(diffs, compareIDField(path+"."+k, rv, cv, ids)...)
	}
	return diffs
}

// compareIDKeyedMap matches a map whose KEYS are opaque ids - either a set
// (e.g. "mailboxIds": {id: true}) or an id-keyed map of values (e.g.
// Foo/set's "updated": {id: patchOrNull}) - using existing id bindings
// first, then falling back to sorted-order pairing for any ids not yet
// bound by an earlier occurrence in this response. Once keys are paired,
// their values are compared recursively (a no-op for the boolean-set case,
// since true always equals true).
func compareIDKeyedMap(path string, ref, cand map[string]any, ids *idCorrespondence) []Difference {
	if len(ref) != len(cand) {
		return []Difference{{Path: path, Reference: ref, Candidate: cand, Reason: fmt.Sprintf("id-keyed map size mismatch: %d vs %d", len(ref), len(cand))}}
	}

	candRemaining := map[string]bool{}
	for k := range cand {
		candRemaining[k] = true
	}

	var unboundRef []string
	var diffs []Difference
	pairs := map[string]string{} // refID -> candID, for matched pairs
	for refID := range ref {
		candID, bound := ids.refToCand[refID]
		if !bound {
			unboundRef = append(unboundRef, refID)
			continue
		}
		if !candRemaining[candID] {
			diffs = append(diffs, Difference{Path: path, Reference: refID, Candidate: cand, Reason: "bound id not present in candidate map"})
			continue
		}
		delete(candRemaining, candID)
		pairs[refID] = candID
	}

	var unboundCand []string
	for k := range candRemaining {
		unboundCand = append(unboundCand, k)
	}
	sort.Strings(unboundRef)
	sort.Strings(unboundCand)
	if len(unboundRef) != len(unboundCand) {
		diffs = append(diffs, Difference{Path: path, Reference: ref, Candidate: cand, Reason: "id-keyed map membership mismatch after applying known bindings"})
		return diffs
	}
	for i := range unboundRef {
		if !ids.link(unboundRef[i], unboundCand[i]) {
			diffs = append(diffs, Difference{Path: path, Reference: unboundRef[i], Candidate: unboundCand[i], Reason: "id mapping inconsistent with an earlier occurrence"})
			continue
		}
		pairs[unboundRef[i]] = unboundCand[i]
	}

	for refID, candID := range pairs {
		diffs = append(diffs, compare(path+"."+refID, ref[refID], cand[candID], ids)...)
	}
	return diffs
}
