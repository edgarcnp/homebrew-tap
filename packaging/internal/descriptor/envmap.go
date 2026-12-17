package descriptor

import (
	"encoding/json"
	"fmt"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
)

// EnvMap is an ordered string map for descriptor env records. Order follows
// the descriptor JSON so rendered .env files and descriptor output match the
// TypeScript toolchain.
type EnvMap struct {
	keys   []string
	values map[string]string
}

// UnmarshalJSON decodes an env object preserving key order.
func (m *EnvMap) UnmarshalJSON(data []byte) error {
	parsed, err := core.ParseOrderedJSON(data)
	if err != nil {
		return err
	}
	object, ok := parsed.(*core.OrderedMap)
	if !ok {
		return fmt.Errorf("env must be an object")
	}
	m.keys = []string{}
	m.values = map[string]string{}
	for _, key := range object.Keys() {
		raw, _ := object.Get(key)
		text, ok := raw.(string)
		if !ok {
			return fmt.Errorf("env %s must be a string", key)
		}
		m.keys = append(m.keys, key)
		m.values[key] = text
	}
	return nil
}

// MarshalJSON renders the env object preserving key order.
func (m EnvMap) MarshalJSON() ([]byte, error) {
	out := core.NewOrderedMap()
	for _, key := range m.keys {
		out.Set(key, m.values[key])
	}
	return json.Marshal(out)
}

// Len returns the number of entries.
func (m *EnvMap) Len() int { return len(m.keys) }

// Keys returns the keys in descriptor order.
func (m *EnvMap) Keys() []string {
	out := make([]string, len(m.keys))
	copy(out, m.keys)
	return out
}

// Get returns a value by key.
func (m *EnvMap) Get(key string) (string, bool) {
	value, ok := m.values[key]
	return value, ok
}
