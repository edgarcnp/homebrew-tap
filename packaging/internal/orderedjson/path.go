package orderedjson

import (
	"strconv"
	"strings"
)

// LookupPath resolves a dotted field path through ordered JSON objects and
// arrays. Numeric segments index arrays; a missing key, out-of-range index or
// null value reports false.
func LookupPath(value any, path string) (any, bool) {
	current := value
	for _, segment := range strings.Split(path, ".") {
		switch typed := current.(type) {
		case *OrderedMap:
			next, ok := typed.Get(segment)
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, false
			}
			current = typed[index]
		default:
			return nil, false
		}
	}
	if current == nil {
		return nil, false
	}
	return current, true
}
