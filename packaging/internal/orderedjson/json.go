package orderedjson

import (
	"bytes"
	"encoding/json"
)

// MarshalJSONIndent renders pretty JSON like JSON.stringify(value, null, 2)
// plus a trailing newline, without HTML escaping.
func MarshalJSONIndent(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func marshalNoHTML(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// MarshalJSONCompact renders compact JSON without HTML escaping or a trailing
// newline.
func MarshalJSONCompact(value any) ([]byte, error) {
	return marshalNoHTML(value)
}
