// Package jscompat centralizes the JavaScript-compatible semantics the
// pipeline's JSON wire contracts rely on: the safe-integer bound, UTF-16
// string length, and JSON encoding without HTML escaping.
package jscompat

import (
	"bytes"
	"encoding/json"
	"unicode/utf16"
)

// MaxSafeInteger is the largest integer JavaScript represents exactly in a
// number.
const MaxSafeInteger int64 = 9007199254740991

// IsSafeInteger reports whether value is within JavaScript's safe-integer
// range.
func IsSafeInteger(value int64) bool {
	return value >= -MaxSafeInteger && value <= MaxSafeInteger
}

// UTF16Len returns the string length in JavaScript UTF-16 code units.
func UTF16Len(value string) int {
	return len(utf16.Encode([]rune(value)))
}

// MarshalIndent renders pretty JSON like JSON.stringify(value, null, 2) plus
// a trailing newline, without HTML escaping.
func MarshalIndent(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// MarshalCompact renders compact JSON without HTML escaping or a trailing
// newline.
func MarshalCompact(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
