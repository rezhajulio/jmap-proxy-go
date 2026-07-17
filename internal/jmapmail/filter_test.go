package jmapmail

import "testing"

func matchEq(field string, value any) func(cond map[string]any) (bool, error) {
	return func(cond map[string]any) (bool, error) {
		return cond[field] == value, nil
	}
}

func TestEvalFilterNilMatchesEverything(t *testing.T) {
	ok, err := evalFilter(nil, matchEq("x", "y"))
	if err != nil || !ok {
		t.Fatalf("nil filter should match unconditionally, got ok=%v err=%v", ok, err)
	}
}

func TestEvalFilterLeafCondition(t *testing.T) {
	filter := map[string]any{"role": "inbox"}
	ok, err := evalFilter(filter, func(cond map[string]any) (bool, error) {
		return cond["role"] == "inbox", nil
	})
	if err != nil || !ok {
		t.Fatalf("expected match, got ok=%v err=%v", ok, err)
	}
}

func TestEvalFilterAnd(t *testing.T) {
	filter := map[string]any{
		"operator": "AND",
		"conditions": []any{
			map[string]any{"a": true},
			map[string]any{"b": true},
		},
	}
	match := func(cond map[string]any) (bool, error) {
		if v, ok := cond["a"]; ok {
			return v == true, nil
		}
		return cond["b"] == true, nil
	}
	ok, err := evalFilter(filter, match)
	if err != nil || !ok {
		t.Fatalf("AND of two true conditions should match, got ok=%v err=%v", ok, err)
	}
}

func TestEvalFilterOr(t *testing.T) {
	filter := map[string]any{
		"operator": "OR",
		"conditions": []any{
			map[string]any{"a": false},
			map[string]any{"b": true},
		},
	}
	match := func(cond map[string]any) (bool, error) {
		if v, ok := cond["a"]; ok {
			return v == true, nil
		}
		return cond["b"] == true, nil
	}
	ok, err := evalFilter(filter, match)
	if err != nil || !ok {
		t.Fatalf("OR with one true condition should match, got ok=%v err=%v", ok, err)
	}
}

func TestEvalFilterNot(t *testing.T) {
	filter := map[string]any{
		"operator":   "NOT",
		"conditions": []any{map[string]any{"a": true}},
	}
	ok, err := evalFilter(filter, matchEq("a", true))
	if err != nil || ok {
		t.Fatalf("NOT true should be false, got ok=%v err=%v", ok, err)
	}
}

func TestEvalFilterUnknownOperator(t *testing.T) {
	filter := map[string]any{"operator": "XOR", "conditions": []any{}}
	_, err := evalFilter(filter, matchEq("a", true))
	if err == nil {
		t.Fatal("expected error for unknown operator")
	}
}

func TestMatchesMailboxFilterRole(t *testing.T) {
	role := "inbox"
	mb := Mailbox{Role: &role}
	ok, err := matchesMailboxFilter(mb, map[string]any{"role": "inbox"})
	if err != nil || !ok {
		t.Fatalf("expected match, got ok=%v err=%v", ok, err)
	}
	ok, err = matchesMailboxFilter(mb, map[string]any{"role": "sent"})
	if err != nil || ok {
		t.Fatalf("expected no match, got ok=%v err=%v", ok, err)
	}
}

func TestMatchesMailboxFilterHasAnyRole(t *testing.T) {
	role := "inbox"
	withRole := Mailbox{Role: &role}
	withoutRole := Mailbox{}

	ok, _ := matchesMailboxFilter(withRole, map[string]any{"hasAnyRole": true})
	if !ok {
		t.Fatal("mailbox with a role should match hasAnyRole:true")
	}
	ok, _ = matchesMailboxFilter(withoutRole, map[string]any{"hasAnyRole": true})
	if ok {
		t.Fatal("mailbox without a role should not match hasAnyRole:true")
	}
}

func TestMatchesMailboxFilterNameSubstring(t *testing.T) {
	mb := Mailbox{Name: "Projects 2026"}
	ok, _ := matchesMailboxFilter(mb, map[string]any{"name": "project"})
	if !ok {
		t.Fatal("expected case-insensitive substring match")
	}
}

func TestMatchesMailboxFilterUnsupportedCondition(t *testing.T) {
	mb := Mailbox{}
	_, err := matchesMailboxFilter(mb, map[string]any{"bogus": "x"})
	if err == nil {
		t.Fatal("expected error for unsupported filter condition")
	}
}
