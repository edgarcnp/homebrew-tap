package orderedjson_test

import (
	"encoding/json"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

func TestMarshalJSONHelpers(t *testing.T) {
	value := map[string]string{"key": "a<b"}
	indented, err := orderedjson.MarshalJSONIndent(value)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(indented), "{\n  \"key\": \"a<b\"\n}\n"; got != want {
		t.Errorf("MarshalJSONIndent = %q, want %q", got, want)
	}
	compact, err := orderedjson.MarshalJSONCompact(value)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(compact), "{\"key\":\"a<b\"}"; got != want {
		t.Errorf("MarshalJSONCompact = %q, want %q", got, want)
	}
	ordered := orderedjson.NewOrderedMap()
	ordered.Set("key", "a&b<c>")
	encodedOrdered, err := orderedjson.MarshalJSONCompact(ordered)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(encodedOrdered), "{\"key\":\"a&b<c>\"}"; got != want {
		t.Errorf("MarshalJSONCompact(OrderedMap) = %q, want %q", got, want)
	}
}

func TestOrderedMapAndEncoding(t *testing.T) {
	m := orderedjson.NewOrderedMap()
	m.Set("b", json.Number("2"))
	m.Set("a", "x")
	m.Set("b", json.Number("3"))
	if got := m.Keys(); len(got) != 2 || got[0] != "b" || got[1] != "a" {
		t.Fatalf("Keys = %v", got)
	}
	if value, ok := m.Get("b"); !ok || value != json.Number("3") {
		t.Errorf("Get(b) = %v, %v", value, ok)
	}
	m.Delete("b")
	if m.Has("b") || len(m.Keys()) != 1 || m.Keys()[0] != "a" {
		t.Errorf("after Delete: %v", m.Keys())
	}
	m.Delete("missing")

	object := orderedjson.NewOrderedMap()
	object.Set("z", json.Number("1"))
	list := []any{true, nil, "x"}
	object.Set("a", list)
	object.Set("empty", orderedjson.NewOrderedMap())
	encoded, err := orderedjson.MarshalJSONCompact(object)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(encoded), "{\"z\":1,\"a\":[true,null,\"x\"],\"empty\":{}}"; got != want {
		t.Errorf("MarshalJSONCompact(OrderedMap) = %q, want %q", got, want)
	}
	pretty, err := orderedjson.EncodeOrderedJSON(object, "\t")
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n\t\"z\": 1,\n\t\"a\": [\n\t\ttrue,\n\t\tnull,\n\t\t\"x\"\n\t],\n\t\"empty\": {}\n}"
	if string(pretty) != want {
		t.Errorf("EncodeOrderedJSON = %q, want %q", string(pretty), want)
	}
}

func TestParseOrderedJSON(t *testing.T) {
	parsed, err := orderedjson.ParseOrderedJSON([]byte("{\"z\":1,\"a\":[true,null,\"x\"]}"))
	if err != nil {
		t.Fatal(err)
	}
	object, ok := parsed.(*orderedjson.OrderedMap)
	if !ok {
		t.Fatalf("parsed = %T", parsed)
	}
	keys := object.Keys()
	if len(keys) != 2 || keys[0] != "z" || keys[1] != "a" {
		t.Errorf("Keys = %v", keys)
	}
	if _, err := orderedjson.ParseOrderedJSON([]byte("{} trailing")); err == nil {
		t.Error("trailing data should fail")
	}
	if _, err := orderedjson.ParseOrderedJSON([]byte("{")); err == nil {
		t.Error("malformed JSON should fail")
	}
}

func TestLookupPath(t *testing.T) {
	parsed, err := orderedjson.ParseOrderedJSON([]byte("{\"nested\":{\"list\":[\"zero\",{\"value\":2}]},\"nil\":null}"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path   string
		want   any
		wantOK bool
	}{
		{"nested.list.0", "zero", true},
		{"nested.list.1.value", json.Number("2"), true},
		{"nested.missing", nil, false},
		{"nested.list.2", nil, false},
		{"nested.list.-1", nil, false},
		{"nested.list.x", nil, false},
		{"nested.list.0.value", nil, false},
		{"nil", nil, false},
		{"", nil, false},
	}
	for _, tc := range cases {
		got, ok := orderedjson.LookupPath(parsed, tc.path)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("LookupPath(%q) = %v, %v; want %v, %v", tc.path, got, ok, tc.want, tc.wantOK)
		}
	}
}
