package descriptor

import (
	"encoding/json"
	"strconv"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

// LookupField renders one dotted field of a descriptor: scalar values as bare
// text, objects and arrays as compact JSON. A missing field or JSON null
// reports false.
func LookupField(d *Descriptor, field string) (string, bool, error) {
	compact, err := orderedjson.MarshalJSONCompact(d)
	if err != nil {
		return "", false, err
	}
	parsed, err := orderedjson.ParseOrderedJSON(compact)
	if err != nil {
		return "", false, err
	}
	value, ok := orderedjson.LookupPath(parsed, field)
	if !ok {
		return "", false, nil
	}
	switch typed := value.(type) {
	case string:
		return typed, true, nil
	case bool:
		return strconv.FormatBool(typed), true, nil
	case json.Number:
		return typed.String(), true, nil
	default:
		encoded, err := orderedjson.MarshalJSONCompact(value)
		if err != nil {
			return "", false, err
		}
		return string(encoded), true, nil
	}
}
