package jmapmail

import (
	"fmt"
	"strings"
)

// evalFilter evaluates an RFC 8620 §5.5 FilterOperator/FilterCondition tree
// (decoded generically as map[string]any) against one object, using match
// to test a leaf FilterCondition.
func evalFilter(filter map[string]any, match func(cond map[string]any) (bool, error)) (bool, error) {
	if filter == nil {
		return true, nil
	}
	if op, ok := filter["operator"]; ok {
		opStr, _ := op.(string)
		rawConds, _ := filter["conditions"].([]any)
		results := make([]bool, 0, len(rawConds))
		for _, rc := range rawConds {
			condMap, ok := rc.(map[string]any)
			if !ok {
				return false, fmt.Errorf("filter condition must be an object")
			}
			r, err := evalFilter(condMap, match)
			if err != nil {
				return false, err
			}
			results = append(results, r)
		}
		switch strings.ToUpper(opStr) {
		case "AND":
			for _, r := range results {
				if !r {
					return false, nil
				}
			}
			return true, nil
		case "OR":
			for _, r := range results {
				if r {
					return true, nil
				}
			}
			return false, nil
		case "NOT":
			for _, r := range results {
				if r {
					return false, nil
				}
			}
			return true, nil
		default:
			return false, fmt.Errorf("unknown filter operator %q", opStr)
		}
	}
	return match(filter)
}
