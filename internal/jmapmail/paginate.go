package jmapmail

import "github.com/monperrus/jmap-proxy-go/internal/jmapserver"

// paginateIDs implements the RFC 8620 §5.5 position/anchor/anchorOffset/
// limit windowing shared by every Foo/query method.
func paginateIDs(ids []string, position int, anchor *string, anchorOffset int, limit *int) (effectivePosition int, page []string, err error) {
	if anchor != nil {
		idx := -1
		for i, id := range ids {
			if id == *anchor {
				idx = i
				break
			}
		}
		if idx < 0 {
			return 0, nil, jmapserver.NewMethodError("anchorNotFound", "anchor id not present in the query result")
		}
		position = idx + anchorOffset
	} else if position < 0 {
		position = len(ids) + position
	}
	if position < 0 {
		position = 0
	}
	if position > len(ids) {
		position = len(ids)
	}

	end := len(ids)
	if limit != nil && position+*limit < end {
		end = position + *limit
	}
	return position, ids[position:end], nil
}
