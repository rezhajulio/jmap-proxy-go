package jmapmail

// nilIfEmptyMap and nilIfEmptySlice let Foo/set handlers build result maps
// with ordinary `m[k] = v` writes (which require a non-nil map) while still
// serializing to JSON `null` for the reference's actual observed behavior
// of omitting created/updated/destroyed/notCreated/notUpdated/notDestroyed
// entirely when there's nothing to report (RFC 8620 §5.3 describes these as
// "null" when empty; jmap-perl omits the key instead - either way, an
// omitempty tag needs a true nil, not a zero-length collection).
func nilIfEmptyMap[K comparable, V any](m map[K]V) map[K]V {
	if len(m) == 0 {
		return nil
	}
	return m
}

func nilIfEmptySlice[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}
