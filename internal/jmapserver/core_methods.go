package jmapserver

import "encoding/json"

// RegisterCoreMethods wires up JMAP Core methods that aren't account-data
// specific.
func RegisterCoreMethods(r *Router) {
	r.Handle("Core/echo", func(ctx *CallContext, args json.RawMessage) (any, error) {
		var v any
		if err := json.Unmarshal(args, &v); err != nil {
			return nil, NewMethodError("invalidArguments", err.Error())
		}
		return v, nil
	})
}
