package descriptor

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// orderedMap preserves insertion order for normalized objects and JSON Schema.
type orderedMap struct {
	keys   []string
	values map[string]any
}

func newOrderedMap() *orderedMap {
	return &orderedMap{values: map[string]any{}}
}

func (m *orderedMap) Set(key string, value any) {
	if _, exists := m.values[key]; !exists {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

func (m *orderedMap) Get(key string) (any, bool) {
	value, ok := m.values[key]
	return value, ok
}

// MarshalJSON renders keys in insertion order.
func (m *orderedMap) MarshalJSON() ([]byte, error) {
	var buffer strings.Builder
	buffer.WriteByte('{')
	for index, key := range m.keys {
		if index > 0 {
			buffer.WriteByte(',')
		}
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		buffer.Write(encodedKey)
		buffer.WriteByte(':')
		encodedValue, err := json.Marshal(m.values[key])
		if err != nil {
			return nil, err
		}
		buffer.Write(encodedValue)
	}
	buffer.WriteByte('}')
	return []byte(buffer.String()), nil
}

// Issue is one schema validation failure.
type Issue struct {
	Path    []string
	Code    string
	Message string
	Keys    []string
}

func formatIssue(label string, issue *Issue) string {
	path := ""
	if len(issue.Path) > 0 {
		path = "." + strings.Join(issue.Path, ".")
	}
	if issue.Code == "unrecognized_keys" {
		parts := make([]string, len(issue.Keys))
		for index, key := range issue.Keys {
			parts[index] = fmt.Sprintf("%s%s.%s is not a known field", label, path, key)
		}
		return strings.Join(parts, "; ")
	}
	return fmt.Sprintf("%s%s: %s", label, path, issue.Message)
}

type undefinedValue struct{}

var undefined = undefinedValue{}

func typeName(value any) string {
	switch value.(type) {
	case undefinedValue:
		return "undefined"
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case json.Number, float64, float32, int, int64, int32:
		return "number"
	case []any:
		return "array"
	case map[string]any, *orderedMap:
		return "object"
	default:
		return "object"
	}
}

func invalidType(expected string, value any, path []string) *Issue {
	return &Issue{
		Path:    path,
		Code:    "invalid_type",
		Message: fmt.Sprintf("Invalid input: expected %s, received %s", expected, typeName(value)),
	}
}

func appendPath(path []string, segment string) []string {
	next := make([]string, len(path)+1)
	copy(next, path)
	next[len(path)] = segment
	return next
}

func enumMessage(values []string) string {
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = fmt.Sprintf("%q", value)
	}
	return "Invalid option: expected one of " + strings.Join(quoted, "|")
}

func containsValue(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func utf16Len(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func validateSchema(schema *Schema, value any, path []string) (any, *Issue) {
	switch schema.Kind {
	case schemaString:
		text, ok := value.(string)
		if !ok {
			return nil, invalidType("string", value, path)
		}
		if schema.MinLength > 0 && utf16Len(text) < schema.MinLength {
			return nil, &Issue{
				Path:    path,
				Code:    "too_small",
				Message: fmt.Sprintf("Too small: expected string to have >=%d characters", schema.MinLength),
			}
		}
		if schema.compiled != nil && !schema.compiled.MatchString(text) {
			message := schema.PatternMessage
			if message == "" {
				message = fmt.Sprintf("Invalid string: must match pattern /%s/", schema.Pattern)
			}
			return nil, &Issue{Path: path, Code: "invalid_format", Message: message}
		}
		return text, nil
	case schemaBoolean:
		flag, ok := value.(bool)
		if !ok {
			return nil, invalidType("boolean", value, path)
		}
		return flag, nil
	case schemaLiteral:
		text, ok := value.(string)
		if !ok || text != schema.Literal {
			return nil, &Issue{
				Path:    path,
				Code:    "invalid_value",
				Message: fmt.Sprintf("Invalid input: expected %q", schema.Literal),
			}
		}
		return text, nil
	case schemaEnum:
		text, ok := value.(string)
		if !ok || !containsValue(schema.Enum, text) {
			return nil, &Issue{Path: path, Code: "invalid_value", Message: enumMessage(schema.Enum)}
		}
		return text, nil
	case schemaArray:
		items, ok := value.([]any)
		if !ok {
			return nil, invalidType("array", value, path)
		}
		if schema.MinItems > 0 && len(items) < schema.MinItems {
			return nil, &Issue{
				Path:    path,
				Code:    "too_small",
				Message: fmt.Sprintf("Too small: expected array to have >=%d items", schema.MinItems),
			}
		}
		out := make([]any, len(items))
		for index, item := range items {
			normalized, issue := validateSchema(schema.Items, item, appendPath(path, strconv.Itoa(index)))
			if issue != nil {
				return nil, issue
			}
			out[index] = normalized
		}
		return out, nil
	case schemaRecord:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, invalidType("record", value, path)
		}
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := newOrderedMap()
		for _, key := range keys {
			normalized, issue := validateSchema(schema.Value, object[key], appendPath(path, key))
			if issue != nil {
				return nil, issue
			}
			out.Set(key, normalized)
		}
		return out, nil
	case schemaObject:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, invalidType("object", value, path)
		}
		known := map[string]bool{}
		out := newOrderedMap()
		for _, field := range schema.Fields {
			known[field.Name] = true
			raw, present := object[field.Name]
			if !present {
				if field.Schema.HasDefault {
					out.Set(field.Name, field.Schema.Default)
					continue
				}
				if field.Optional {
					continue
				}
				normalized, issue := validateSchema(field.Schema, undefined, appendPath(path, field.Name))
				if issue != nil {
					return nil, issue
				}
				out.Set(field.Name, normalized)
				continue
			}
			normalized, issue := validateSchema(field.Schema, raw, appendPath(path, field.Name))
			if issue != nil {
				return nil, issue
			}
			out.Set(field.Name, normalized)
		}
		var unknown []string
		for key := range object {
			if !known[key] {
				unknown = append(unknown, key)
			}
		}
		sort.Strings(unknown)
		if len(unknown) > 0 {
			return nil, &Issue{Path: path, Code: "unrecognized_keys", Keys: unknown}
		}
		return out, nil
	case schemaUnion:
		for _, option := range schema.Options {
			if normalized, issue := validateSchema(option, value, path); issue == nil {
				return normalized, nil
			}
		}
		for _, option := range schema.Options {
			if option.Kind == schemaArray {
				if _, ok := value.([]any); ok {
					_, issue := validateSchema(option, value, path)
					return nil, issue
				}
			}
		}
		return nil, &Issue{Path: path, Code: "invalid_union", Message: "Invalid input"}
	case schemaOneOf:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, invalidType("object", value, path)
		}
		rawKind, _ := object[schema.Discriminator]
		kind, _ := rawKind.(string)
		var branch *Schema
		options := make([]string, 0, len(schema.Branches))
		for _, candidate := range schema.Branches {
			if candidate.Kind == schemaObject && len(candidate.Fields) > 0 && candidate.Fields[0].Schema.Kind == schemaLiteral {
				options = append(options, candidate.Fields[0].Schema.Literal)
				if candidate.Fields[0].Schema.Literal == kind {
					branch = candidate
				}
			}
		}
		if branch == nil {
			return nil, &Issue{
				Path:    appendPath(path, schema.Discriminator),
				Code:    "invalid_union",
				Message: fmt.Sprintf("Invalid discriminator value. Expected '%s'", strings.Join(options, "' | '")),
			}
		}
		return validateSchema(branch, value, path)
	default:
		return nil, &Issue{Path: path, Message: "unsupported schema kind"}
	}
}
