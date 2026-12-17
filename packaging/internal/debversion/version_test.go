package debversion_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/debversion"
)

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want debversion.Ordering
	}{
		{"1.133.0-1786487972", "1.133.0-1786487973", -1},
		{"1.133.0", "1.133.0", 0},
		{"1.0~beta1", "1.0", -1},
		{"1.0~", "1.0", -1},
		{"1.0", "1.0a", -1},
		{"1.0a", "1.0aa", -1},
		{"1.0a", "1.0+", -1},
		{"1a", "1.0", -1},
		{"1.0", "1.0.", -1},
		{"1:1.0", "2.0", 1},
		{"2.0", "1:1.0", -1},
		{"1.007", "1.7", 0},
		{"1.0-1", "1.0.1-1", -1},
		{"1.0-1", "1.0-1a", -1},
		{"0.22.3-3215", "0.22.3", 1},
	}
	for _, tc := range cases {
		got, err := debversion.CompareDebVersions(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Errorf("CompareDebVersions(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, err, tc.want)
		}
		reverse, err := debversion.CompareDebVersions(tc.b, tc.a)
		wantReverse := -tc.want
		if err != nil || reverse != wantReverse {
			t.Errorf("CompareDebVersions(%q, %q) = %d, %v; want %d", tc.b, tc.a, reverse, err, wantReverse)
		}
	}
	for _, bad := range [][2]string{{"../etc/passwd", "1.0"}, {"1.0", "a1.0"}, {"1.0", ""}} {
		if _, err := debversion.CompareDebVersions(bad[0], bad[1]); err == nil || !strings.Contains(err.Error(), "Invalid package version") {
			t.Errorf("CompareDebVersions(%q, %q) error = %v", bad[0], bad[1], err)
		}
	}
	parsed, err := debversion.ParseDebVersion("1:2.3-4")
	if err != nil || parsed != (debversion.DebVersionParts{Epoch: "1", Upstream: "2.3", Revision: "4"}) {
		t.Errorf("ParseDebVersion = %+v, %v", parsed, err)
	}
	parsed, err = debversion.ParseDebVersion("2.3")
	if err != nil || parsed != (debversion.DebVersionParts{Epoch: "0", Upstream: "2.3", Revision: ""}) {
		t.Errorf("ParseDebVersion(2.3) = %+v, %v", parsed, err)
	}
	if _, err := debversion.ParseDebVersion("1.0_x"); err == nil {
		t.Error("ParseDebVersion(1.0_x) should fail")
	}
	sorted, err := debversion.SortDebVersions([]string{"1.0.109a", "1.0.109-1", "1.0.109", "1.0.10", "1.0.9", "1.0.109~beta"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1.0.9", "1.0.10", "1.0.109~beta", "1.0.109", "1.0.109-1", "1.0.109a"}
	if !reflect.DeepEqual(sorted, want) {
		t.Errorf("SortDebVersions = %v, want %v", sorted, want)
	}
	input := []string{"1.0.0", "0.9.0"}
	sorted, err = debversion.SortDebVersions(input)
	if err != nil || !reflect.DeepEqual(sorted, []string{"0.9.0", "1.0.0"}) || !reflect.DeepEqual(input, []string{"1.0.0", "0.9.0"}) {
		t.Errorf("SortDebVersions copy = %v, input %v, err %v", sorted, input, err)
	}
	if _, err := debversion.SortDebVersions([]string{"v1.0.0"}); err == nil {
		t.Error("SortDebVersions(v1.0.0) should fail")
	}
}
