package jscompat_test

import (
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

func TestMarshalHelpers(t *testing.T) {
	value := map[string]string{"key": "a<b"}
	indented, err := jscompat.MarshalIndent(value)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(indented), "{\n  \"key\": \"a<b\"\n}\n"; got != want {
		t.Errorf("MarshalIndent = %q, want %q", got, want)
	}
	compact, err := jscompat.MarshalCompact(value)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(compact), "{\"key\":\"a<b\"}"; got != want {
		t.Errorf("MarshalCompact = %q, want %q", got, want)
	}
	ordered := orderedjson.NewOrderedMap()
	ordered.Set("key", "a&b<c>")
	encodedOrdered, err := jscompat.MarshalCompact(ordered)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(encodedOrdered), "{\"key\":\"a&b<c>\"}"; got != want {
		t.Errorf("MarshalCompact(OrderedMap) = %q, want %q", got, want)
	}
}

func TestSafeIntegerBounds(t *testing.T) {
	if !jscompat.IsSafeInteger(jscompat.MaxSafeInteger) || !jscompat.IsSafeInteger(-jscompat.MaxSafeInteger) {
		t.Error("bounds should be safe")
	}
	if jscompat.IsSafeInteger(jscompat.MaxSafeInteger+1) || jscompat.IsSafeInteger(-jscompat.MaxSafeInteger-1) {
		t.Error("outside bounds should be unsafe")
	}
}

func TestUTF16Len(t *testing.T) {
	if got := jscompat.UTF16Len("abc"); got != 3 {
		t.Errorf("ASCII length = %d, want 3", got)
	}
	if got := jscompat.UTF16Len("😀"); got != 2 {
		t.Errorf("astral length = %d, want 2", got)
	}
}
