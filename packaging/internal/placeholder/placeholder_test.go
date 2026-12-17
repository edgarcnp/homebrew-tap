package placeholder_test

import (
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/placeholder"
)

func TestTemplatePlaceholders(t *testing.T) {
	cases := []struct {
		template string
		values   map[string]string
		want     string
	}{
		{"app-{version}-{arch}.deb", map[string]string{"version": "1.2.3", "arch": "amd64"}, "app-1.2.3-amd64.deb"},
		{"app-{version}-{arch}.deb", map[string]string{"version": "1.2.3"}, "app-1.2.3-{arch}.deb"},
		{"app-{version}.deb", map[string]string{"version": "$1{arch}"}, "app-$1{arch}.deb"},
		{"{version}", map[string]string{"version": "{arch}", "arch": "amd64"}, "{arch}"},
		{"{version}", map[string]string{"arch": "amd64", "version": "{arch}"}, "{arch}"},
	}
	for _, tc := range cases {
		if got := placeholder.SubstitutePlaceholders(tc.template, tc.values); got != tc.want {
			t.Errorf("SubstitutePlaceholders(%q) = %q, want %q", tc.template, got, tc.want)
		}
	}
	if !placeholder.HasPlaceholder("app-{version}.deb") || placeholder.HasPlaceholder("fixed.deb") {
		t.Error("HasPlaceholder wrong")
	}
}
