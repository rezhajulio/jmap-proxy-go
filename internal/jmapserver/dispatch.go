package jmapserver

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// MethodCall is a single [name, arguments, callId] tuple, as sent in
// Request.MethodCalls and returned in Response.MethodResponses.
type MethodCall struct {
	Name string
	Args json.RawMessage
	ID   string
}

func (c MethodCall) MarshalJSON() ([]byte, error) {
	args := c.Args
	if args == nil {
		args = json.RawMessage("{}")
	}
	return json.Marshal([3]json.RawMessage{
		mustMarshal(c.Name), args, mustMarshal(c.ID),
	})
}

func (c *MethodCall) UnmarshalJSON(data []byte) error {
	var tuple [3]json.RawMessage
	if err := json.Unmarshal(data, &tuple); err != nil {
		return fmt.Errorf("method call must be a 3-element array: %w", err)
	}
	if err := json.Unmarshal(tuple[0], &c.Name); err != nil {
		return fmt.Errorf("method call name: %w", err)
	}
	c.Args = tuple[1]
	if err := json.Unmarshal(tuple[2], &c.ID); err != nil {
		return fmt.Errorf("method call id: %w", err)
	}
	return nil
}

func mustMarshal(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// Request is the RFC 8620 §3.3 Request object.
type Request struct {
	Using       []string          `json:"using"`
	MethodCalls []MethodCall      `json:"methodCalls"`
	CreatedIDs  map[string]string `json:"createdIds,omitempty"`
}

// Response is the RFC 8620 §3.4 Response object.
type Response struct {
	MethodResponses []MethodCall      `json:"methodResponses"`
	CreatedIDs      map[string]string `json:"createdIds,omitempty"`
	SessionState    string            `json:"sessionState"`
}

// ProblemDetail is an RFC 7807 problem-detail body, used for request-level
// JMAP errors (RFC 8620 §3.5.1): notJSON, notRequest, unknownCapability,
// limit, etc. The "type" URI is relative, per RFC 8620 ("urn:ietf:params:jmap:error:xxx").
type ProblemDetail struct {
	Type   string `json:"type"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
	Limit  string `json:"limit,omitempty"`
}

func (p *ProblemDetail) Error() string { return p.Type + ": " + p.Detail }

func problem(errType string, status int, detail string) *ProblemDetail {
	return &ProblemDetail{Type: "urn:ietf:params:jmap:error:" + errType, Status: status, Detail: detail}
}

// MethodError builds a method-level ["error", {type: ...}, callId] response,
// per RFC 8620 §3.5.2.
func MethodError(callID, errType, description string) MethodCall {
	args := map[string]any{"type": errType}
	if description != "" {
		args["description"] = description
	}
	return MethodCall{Name: "error", Args: mustMarshal(args), ID: callID}
}

// MethodHandler implements one JMAP method (e.g. "Mailbox/get"). ctx carries
// per-request state (authenticated account, resolved args) and priorResponses
// is used to resolve back-references from later calls in the same request.
type MethodHandler func(ctx *CallContext, args json.RawMessage) (result any, err error)

// CallContext is passed to a MethodHandler for a single method call within a
// batched request.
type CallContext struct {
	AccountID string
	Username  string
	// ReadOnly is set when the request authenticated with a read-only
	// token; Dispatch then refuses every non-read method.
	ReadOnly bool
	// Values holds request-scoped state set up by Server.PrepareContext
	// (e.g. an IMAP connection), so method handlers in other packages don't
	// need jmapserver to know about their concrete types.
	Values map[string]any
}

// Router dispatches method calls by name and resolves the capabilities a
// request declares via "using".
type Router struct {
	handlers map[string]MethodHandler
	// KnownCapabilities lists capability URIs this server understands,
	// independent of whether a handler is registered for every method in it.
	KnownCapabilities map[string]bool
}

func NewRouter() *Router {
	return &Router{
		handlers: map[string]MethodHandler{},
		KnownCapabilities: map[string]bool{
			CapCore:       true,
			CapMail:       true,
			CapSubmission: true,
			CapQuota:      true,
		},
	}
}

func (r *Router) Handle(method string, h MethodHandler) {
	r.handlers[method] = h
}

// ValidateRequest performs the RFC 8620 §3.3/§3.5.1 request-level checks
// that must happen before any method call runs.
func (r *Router) ValidateRequest(req *Request) *ProblemDetail {
	if len(req.Using) == 0 {
		return problem("notRequest", 400, "\"using\" must be a non-empty array of capability URIs")
	}
	for _, cap := range req.Using {
		if !r.KnownCapabilities[cap] {
			p := problem("unknownCapability", 400, "unknown capability: "+cap)
			p.Limit = cap
			return p
		}
	}
	if req.MethodCalls == nil {
		return problem("notRequest", 400, "\"methodCalls\" must be an array")
	}
	return nil
}

// Dispatch runs every method call in order, resolving "#property" result
// references against earlier responses in the same batch (RFC 8620 §3.7)
// and substituting "#creationId" argument values with the id a prior
// Foo/set create actually assigned (RFC 8620 §3.6.1), and returns the
// accumulated method responses plus the merged creation-id map (client-
// supplied req.CreatedIDs plus every id minted by a Foo/set "created" this
// batch), for the caller to echo back as the Response's top-level
// "createdIds" (RFC 8620 §3.4).
func (r *Router) Dispatch(ctx *CallContext, req *Request) ([]MethodCall, map[string]string) {
	responses := make([]MethodCall, 0, len(req.MethodCalls))
	createdIDs := map[string]string{}
	for k, v := range req.CreatedIDs {
		createdIDs[k] = v
	}

	for _, call := range req.MethodCalls {
		resolvedArgs, err := resolveReferences(call.Args, responses, createdIDs)
		if err != nil {
			responses = append(responses, MethodError(call.ID, "invalidResultReference", err.Error()))
			continue
		}
		resolvedArgs = substituteCreationIDs(resolvedArgs, createdIDs)

		if ctx.ReadOnly && !IsReadMethod(call.Name) {
			responses = append(responses, MethodError(call.ID, "forbidden", "read-only token cannot call "+call.Name))
			continue
		}

		handler, ok := r.handlers[call.Name]
		if !ok {
			responses = append(responses, MethodError(call.ID, "unknownMethod", "no handler for "+call.Name))
			continue
		}

		result, err := handler(ctx, resolvedArgs)
		if err != nil {
			if me, ok := err.(*MethodErrorValue); ok {
				responses = append(responses, MethodError(call.ID, me.Type, me.Description))
			} else {
				responses = append(responses, MethodError(call.ID, "serverFail", err.Error()))
			}
			continue
		}

		resultArgs := mustMarshal(result)
		collectCreatedIDs(resultArgs, createdIDs)
		responses = append(responses, MethodCall{Name: call.Name, Args: resultArgs, ID: call.ID})
	}

	return responses, createdIDs
}

// substituteCreationIDs replaces any string value of the form "#creationId"
// anywhere in args with the real id, when that creationId is already known
// (from an earlier Foo/set create in this batch, or client-supplied). A
// "#creationId" with no known match is left as-is - the method call will
// simply fail downstream (e.g. notFound) rather than a dedicated
// invalidResultReference rejection, a deliberately simpler approximation
// of the full RFC 8620 §3.6.1 behavior.
func substituteCreationIDs(args json.RawMessage, createdIDs map[string]string) json.RawMessage {
	if len(createdIDs) == 0 {
		return args
	}
	var v any
	if err := json.Unmarshal(args, &v); err != nil {
		return args
	}
	return mustMarshal(substituteCreationIDsValue(v, createdIDs))
}

func substituteCreationIDsValue(v any, createdIDs map[string]string) any {
	switch t := v.(type) {
	case string:
		if strings.HasPrefix(t, "#") {
			if id, ok := createdIDs[strings.TrimPrefix(t, "#")]; ok {
				return id
			}
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = substituteCreationIDsValue(val, createdIDs)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = substituteCreationIDsValue(val, createdIDs)
		}
		return out
	default:
		return v
	}
}

// collectCreatedIDs merges any Foo/set-shaped "created" map's ids
// (RFC 8620 §5.3) into createdIDs, keyed by creationId, so later method
// calls in the same batch can reference them via "#creationId".
func collectCreatedIDs(resultArgs json.RawMessage, createdIDs map[string]string) {
	var result struct {
		Created map[string]struct {
			ID string `json:"id"`
		} `json:"created"`
	}
	if err := json.Unmarshal(resultArgs, &result); err != nil {
		return
	}
	for creationID, obj := range result.Created {
		if obj.ID != "" {
			createdIDs[creationID] = obj.ID
		}
	}
}

// MethodErrorValue lets a handler signal a specific JMAP method-level error
// type (RFC 8620 §3.6.2), e.g. "invalidArguments" or "notFound".
type MethodErrorValue struct {
	Type        string
	Description string
}

func (e *MethodErrorValue) Error() string { return e.Type + ": " + e.Description }

func NewMethodError(errType, description string) error {
	return &MethodErrorValue{Type: errType, Description: description}
}

// resolveReferences walks args looking for single-key objects of the form
// {"resultOf": callId, "name": methodName, "path": jsonPointer} anywhere a
// property is expected, per RFC 8620 §3.7 ("ResultReference"). The argument
// name is the referenced property's name prefixed with "#" (e.g. "#ids"
// resolves into "ids"), so we look for object keys containing "#"
// (a trailing-"#" spelling such as "ids#" is accepted too) and replace
// them with the dereferenced value under the un-prefixed key.
func resolveReferences(args json.RawMessage, prior []MethodCall, createdIDs map[string]string) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(args, &obj); err != nil {
		// Not an object (or invalid) - nothing to resolve, pass through as-is.
		return args, nil
	}

	resolved := map[string]json.RawMessage{}
	for k, v := range obj {
		// RFC 8620 section 3.7 names the argument "#propName", but some
		// clients send "propName#" instead (e.g. "#ids" vs "ids#"). Accept
		// either spelling: any key containing "#" whose value is a result-
		// reference object is resolved into the un-prefixed property name.
		if !strings.Contains(k, "#") {
			resolved[k] = v
			continue
		}

		var ref struct {
			ResultOf string `json:"resultOf"`
			Name     string `json:"name"`
			Path     string `json:"path"`
		}
		if err := json.Unmarshal(v, &ref); err != nil {
			return nil, fmt.Errorf("invalid result reference for %q: %w", k, err)
		}

		var source *MethodCall
		for i := range prior {
			if prior[i].ID == ref.ResultOf && prior[i].Name == ref.Name {
				source = &prior[i]
			}
		}
		if source == nil {
			return nil, fmt.Errorf("result reference %q: no prior call %q named %q", k, ref.ResultOf, ref.Name)
		}

		var sourceVal any
		if err := json.Unmarshal(source.Args, &sourceVal); err != nil {
			return nil, fmt.Errorf("result reference %q: %w", k, err)
		}
		val, err := jsonPointer(sourceVal, ref.Path)
		if err != nil {
			return nil, fmt.Errorf("result reference %q: %w", k, err)
		}

		propName := strings.Trim(k, "#")
		resolved[propName] = mustMarshal(val)
	}

	return mustMarshal(resolved), nil
}

// jsonPointer resolves a JMAP JSON pointer-like path (RFC 8620 §3.7), which
// extends RFC 6901 with a "*" wildcard segment that maps over an array and
// flattens the results.
func jsonPointer(v any, path string) (any, error) {
	if path == "" || path == "/" {
		return v, nil
	}
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return walkPointer(v, segments)
}

func walkPointer(v any, segments []string) (any, error) {
	if len(segments) == 0 {
		return v, nil
	}
	seg := unescapePointer(segments[0])
	rest := segments[1:]

	if seg == "*" {
		arr, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("wildcard applied to non-array value")
		}
		var out []any
		for _, item := range arr {
			res, err := walkPointer(item, rest)
			if err != nil {
				return nil, err
			}
			if sub, ok := res.([]any); ok {
				out = append(out, sub...)
			} else {
				out = append(out, res)
			}
		}
		return out, nil
	}

	switch t := v.(type) {
	case map[string]any:
		next, ok := t[seg]
		if !ok {
			return nil, fmt.Errorf("path segment %q not found", seg)
		}
		return walkPointer(next, rest)
	case []any:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= len(t) {
			return nil, fmt.Errorf("invalid array index %q", seg)
		}
		return walkPointer(t[idx], rest)
	default:
		return nil, fmt.Errorf("cannot descend into path segment %q", seg)
	}
}

func unescapePointer(s string) string {
	s = strings.ReplaceAll(s, "~1", "/")
	s = strings.ReplaceAll(s, "~0", "~")
	return s
}
