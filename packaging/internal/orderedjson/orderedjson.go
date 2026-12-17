package orderedjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// OrderedMap preserves JSON object key insertion order through validation and
// re-serialization, matching JavaScript object key order.
type OrderedMap struct {
	keys   []string
	values map[string]any
}

// NewOrderedMap builds an empty ordered map.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{values: map[string]any{}}
}

// Set stores a key, appending it on first insertion.
func (m *OrderedMap) Set(key string, value any) {
	if _, exists := m.values[key]; !exists {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

// Get returns a key's value.
func (m *OrderedMap) Get(key string) (any, bool) {
	value, ok := m.values[key]
	return value, ok
}

// Has reports whether a key is present.
func (m *OrderedMap) Has(key string) bool {
	_, ok := m.values[key]
	return ok
}

// Delete removes a key, preserving the order of the rest.
func (m *OrderedMap) Delete(key string) {
	if _, exists := m.values[key]; !exists {
		return
	}
	delete(m.values, key)
	for index, existing := range m.keys {
		if existing == key {
			m.keys = append(m.keys[:index], m.keys[index+1:]...)
			break
		}
	}
}

// Keys returns the keys in insertion order.
func (m *OrderedMap) Keys() []string {
	out := make([]string, len(m.keys))
	copy(out, m.keys)
	return out
}

// MarshalJSON renders keys in insertion order.
func (m *OrderedMap) MarshalJSON() ([]byte, error) {
	var buffer strings.Builder
	buffer.WriteByte('{')
	for index, key := range m.keys {
		if index > 0 {
			buffer.WriteByte(',')
		}
		var encodedKey bytes.Buffer
		if err := writeJSONString(&encodedKey, key); err != nil {
			return nil, err
		}
		buffer.Write(encodedKey.Bytes())
		buffer.WriteByte(':')
		encodedValue, err := marshalNoHTML(m.values[key])
		if err != nil {
			return nil, err
		}
		buffer.Write(encodedValue)
	}
	buffer.WriteByte('}')
	return []byte(buffer.String()), nil
}

// ParseOrderedJSON parses one strict JSON value, keeping object key order and
// exact number text.
func ParseOrderedJSON(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := parseOrderedValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("unexpected trailing data")
		}
		return nil, err
	}
	return value, nil
}

func parseOrderedValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); ok {
		switch delim {
		case '{':
			out := NewOrderedMap()
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, fmt.Errorf("unexpected object key")
				}
				value, err := parseOrderedValue(decoder)
				if err != nil {
					return nil, err
				}
				out.Set(key, value)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return out, nil
		case '[':
			items := []any{}
			for decoder.More() {
				item, err := parseOrderedValue(decoder)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return items, nil
		}
	}
	return token, nil
}

// EncodeOrderedJSON renders a parsed JSON value with the given indentation
// string, matching JSON.stringify(value, null, indent) layout for objects and
// arrays.
func EncodeOrderedJSON(value any, indent string) ([]byte, error) {
	var buffer bytes.Buffer
	if err := writeOrderedJSON(&buffer, value, indent, 0); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func writeJSONString(buffer *bytes.Buffer, value string) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return err
	}
	text := encoded.String()
	if strings.HasSuffix(text, "\n") {
		text = text[:len(text)-1]
	}
	buffer.WriteString(text)
	return nil
}

func writeOrderedJSON(buffer *bytes.Buffer, value any, indent string, depth int) error {
	prefix := strings.Repeat(indent, depth)
	switch typed := value.(type) {
	case nil:
		buffer.WriteString("null")
	case bool:
		if typed {
			buffer.WriteString("true")
		} else {
			buffer.WriteString("false")
		}
	case string:
		return writeJSONString(buffer, typed)
	case json.Number:
		buffer.WriteString(typed.String())
	case *OrderedMap:
		keys := typed.Keys()
		if len(keys) == 0 {
			buffer.WriteString("{}")
			return nil
		}
		buffer.WriteString("{\n")
		for index, key := range keys {
			if index > 0 {
				buffer.WriteString(",\n")
			}
			buffer.WriteString(prefix)
			buffer.WriteString(indent)
			if err := writeJSONString(buffer, key); err != nil {
				return err
			}
			buffer.WriteString(": ")
			item, _ := typed.Get(key)
			if err := writeOrderedJSON(buffer, item, indent, depth+1); err != nil {
				return err
			}
		}
		buffer.WriteString("\n")
		buffer.WriteString(prefix)
		buffer.WriteString("}")
	case []any:
		if len(typed) == 0 {
			buffer.WriteString("[]")
			return nil
		}
		buffer.WriteString("[\n")
		for index, item := range typed {
			if index > 0 {
				buffer.WriteString(",\n")
			}
			buffer.WriteString(prefix)
			buffer.WriteString(indent)
			if err := writeOrderedJSON(buffer, item, indent, depth+1); err != nil {
				return err
			}
		}
		buffer.WriteString("\n")
		buffer.WriteString(prefix)
		buffer.WriteString("]")
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		buffer.Write(encoded)
	}
	return nil
}
