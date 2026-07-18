package jmapmail

// SetError is the RFC 8620 §5.3 SetError object, used in a Foo/set
// response's notCreated/notUpdated/notDestroyed maps.
type SetError struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Properties  []string `json:"properties,omitempty"`
}

func setError(errType, description string) SetError {
	return SetError{Type: errType, Description: description}
}

func invalidProperties(description string, properties ...string) SetError {
	return SetError{Type: "invalidProperties", Description: description, Properties: properties}
}
