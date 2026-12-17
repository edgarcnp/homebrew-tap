package core_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
)

func TestArchitectureTables(t *testing.T) {
	if core.AppImageArch[core.Amd64] != "x86_64" || core.AppImageArch[core.Arm64] != "aarch64" {
		t.Fatalf("AppImageArch = %v", core.AppImageArch)
	}
	if core.BrewArch[core.Amd64] != "x86_64" || core.BrewArch[core.Arm64] != "arm64" {
		t.Fatalf("BrewArch = %v", core.BrewArch)
	}
	cases := map[string]core.Architecture{
		"amd64": core.Amd64, "x86_64": core.Amd64,
		"arm64": core.Arm64, "aarch64": core.Arm64,
	}
	for input, want := range cases {
		got, err := core.ResolveArchitecture(input)
		if err != nil || got != want {
			t.Errorf("ResolveArchitecture(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := core.ResolveArchitecture("riscv64"); err == nil || !strings.Contains(err.Error(), "Unsupported AppImage architecture") {
		t.Errorf("ResolveArchitecture(riscv64) error = %v", err)
	}
	if got, err := core.ResolveBrewArch("x86_64"); err != nil || got != core.Amd64 {
		t.Errorf("ResolveBrewArch(x86_64) = %q, %v", got, err)
	}
	if _, err := core.ResolveBrewArch("i686"); err == nil || !strings.Contains(err.Error(), "unsupported depends_on arch") {
		t.Errorf("ResolveBrewArch(i686) error = %v", err)
	}
}

func TestGuards(t *testing.T) {
	if _, err := core.SingleLine("ok", "value"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"bad\nnext", "bad\rnext", "bad\x00"} {
		if _, err := core.SingleLine(bad, "value"); err == nil || !strings.Contains(err.Error(), "newlines or NUL") {
			t.Errorf("SingleLine(%q) error = %v", bad, err)
		}
	}
	u, err := core.AssertHTTPSURL("https://example.com/x", "url")
	if err != nil || u.Hostname() != "example.com" {
		t.Fatalf("AssertHTTPSURL = %v, %v", u, err)
	}
	for raw, want := range map[string]string{
		"http://example.com/x":      "must be https",
		"https://example.com/x?y=1": "query or fragment",
		"https://example.com/x#y":   "query or fragment",
		"not a url":                 "Invalid url",
	} {
		if _, err := core.AssertHTTPSURL(raw, "url"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("AssertHTTPSURL(%q) error = %v, want %q", raw, err, want)
		}
	}
	parent := t.TempDir()
	inside := filepath.Join(parent, "meta.json")
	if got, err := core.Inside(inside, parent, "metadataPath"); err != nil || got != inside {
		t.Errorf("Inside valid = %q, %v", got, err)
	}
	for _, bad := range []string{filepath.Join(parent, "..", "etc", "passwd"), "/etc/passwd"} {
		if _, err := core.Inside(bad, parent, "metadataPath"); err == nil || !strings.Contains(err.Error(), "must be inside") {
			t.Errorf("Inside(%q) error = %v", bad, err)
		}
	}
	if err := core.SameLength("abc", "xyz", "patch"); err != nil {
		t.Fatal(err)
	}
	if err := core.SameLength("abc", "xy", "patch"); err == nil || !strings.Contains(err.Error(), "length mismatch") {
		t.Errorf("SameLength error = %v", err)
	}
	allowedHosts := []string{"github.com", "github-releases.githubusercontent.com", "release-assets.githubusercontent.com"}
	for _, host := range allowedHosts[1:] {
		found := false
		for _, h := range core.GitHubAssetHosts {
			if h == host {
				found = true
			}
		}
		if !found {
			t.Errorf("GitHubAssetHosts missing %s", host)
		}
	}
	evil, _ := core.AssertHTTPSURL("https://evil.example/asset", "url")
	err = core.HostAllowed(evil, core.GitHubAssetHosts, "download")
	var guardErr *core.GuardViolationError
	if !errors.As(err, &guardErr) || !strings.Contains(err.Error(), "Unexpected download host (evil.example)") {
		t.Errorf("HostAllowed error = %v", err)
	}
	if err := core.HostAllowed(evil, []string{"evil.example"}, "download"); err != nil {
		t.Errorf("HostAllowed allowed = %v", err)
	}
	ported, _ := core.AssertHTTPSURL("https://evil.example:8443/x", "url")
	if err := core.HostAllowed(ported, []string{"evil.example"}, "download"); err == nil || !strings.Contains(err.Error(), "evil.example:8443") {
		t.Errorf("HostAllowed port error = %v", err)
	}
	if got, err := core.PositiveSize(10, 100, "size"); err != nil || got != 10 {
		t.Errorf("PositiveSize valid = %d, %v", got, err)
	}
	for _, bad := range []int64{0, 101, -1} {
		if _, err := core.PositiveSize(bad, 100, "size"); err == nil || !strings.Contains(err.Error(), "not a sane byte count") {
			t.Errorf("PositiveSize(%d) error = %v", bad, err)
		}
	}
	if got, err := core.Sha256Hex(strings.Repeat("a", 64), "sha256"); err != nil || got != strings.Repeat("a", 64) {
		t.Errorf("Sha256Hex valid = %q, %v", got, err)
	}
	if _, err := core.Sha256Hex("abc", "sha256"); err == nil || !strings.Contains(err.Error(), "Invalid sha256") {
		t.Errorf("Sha256Hex bad error = %v", err)
	}
	if err := core.Matches("v1.2.3", core.SafeReference, "tag"); err != nil {
		t.Errorf("Matches valid = %v", err)
	}
}

func validMetadata() map[string]any {
	return map[string]any{
		"package":        "code",
		"version":        "1.137.0",
		"architecture":   "amd64",
		"repositoryPath": "pool/main/c/code/code_1.137.0-1786487972_amd64.deb",
		"sha256":         strings.Repeat("a", 64),
		"size":           1234,
		"repository":     "https://packages.microsoft.com/repos/code",
		"path":           "/tmp/code.deb",
	}
}

func TestMetadata(t *testing.T) {
	md, err := core.AssertMetadata(validMetadata(), "metadata")
	if err != nil {
		t.Fatal(err)
	}
	if got := core.MetadataURL(md); got != "https://packages.microsoft.com/repos/code/pool/main/c/code/code_1.137.0-1786487972_amd64.deb" {
		t.Errorf("MetadataURL = %q", got)
	}
	badCases := []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{"architecture", func(m map[string]any) { m["architecture"] = "sparc" }, "architecture"},
		{"sha256", func(m map[string]any) { m["sha256"] = "nope" }, "sha256"},
		{"size", func(m map[string]any) { m["size"] = -1 }, "byte count"},
		{"repositoryPath escape", func(m map[string]any) { m["repositoryPath"] = "../../etc/passwd" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath empty", func(m map[string]any) { m["repositoryPath"] = "" }, "must not be empty"},
		{"repository http", func(m map[string]any) { m["repository"] = "http://example.com" }, "must be https"},
		{"version", func(m map[string]any) { m["version"] = "v1" }, "Invalid metadata.version"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := validMetadata()
			tc.mutate(raw)
			if _, err := core.AssertMetadata(raw, "metadata"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("AssertMetadata error = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := core.AssertMetadata("not an object", "metadata"); err == nil || !strings.Contains(err.Error(), "not an object") {
		t.Errorf("AssertMetadata non-object error = %v", err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "metadata.json")
	if err := core.WriteMetadata(file, md); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{
		"version": "1.137.0",
		"sha256":  strings.Repeat("a", 64),
		"url":     "https://packages.microsoft.com/repos/code/pool/main/c/code/code_1.137.0-1786487972_amd64.deb",
		"path":    "/tmp/code.deb",
	} {
		got, err := core.ReadMetadataField(file, field)
		if err != nil || got != want {
			t.Errorf("ReadMetadataField(%q) = %q, %v; want %q", field, got, err, want)
		}
	}
	if _, err := core.ReadMetadataField(file, "nope"); err == nil || !strings.Contains(err.Error(), "Unknown metadata field") {
		t.Errorf("unknown field error = %v", err)
	}
	nullPath := validMetadata()
	nullPath["path"] = nil
	mdNull, err := core.AssertMetadata(nullPath, "metadata")
	if err != nil {
		t.Fatal(err)
	}
	if err := core.WriteMetadata(file, mdNull); err != nil {
		t.Fatal(err)
	}
	if got, err := core.ReadMetadataField(file, "path"); err != nil || got != file {
		t.Errorf("null path field = %q, %v; want metadata path %q", got, err, file)
	}
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want core.Ordering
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
		got, err := core.CompareDebVersions(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Errorf("CompareDebVersions(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, err, tc.want)
		}
		reverse, err := core.CompareDebVersions(tc.b, tc.a)
		wantReverse := -tc.want
		if err != nil || reverse != wantReverse {
			t.Errorf("CompareDebVersions(%q, %q) = %d, %v; want %d", tc.b, tc.a, reverse, err, wantReverse)
		}
	}
	for _, bad := range [][2]string{{"../etc/passwd", "1.0"}, {"1.0", "a1.0"}, {"1.0", ""}} {
		if _, err := core.CompareDebVersions(bad[0], bad[1]); err == nil || !strings.Contains(err.Error(), "Invalid package version") {
			t.Errorf("CompareDebVersions(%q, %q) error = %v", bad[0], bad[1], err)
		}
	}
	parsed, err := core.ParseDebVersion("1:2.3-4")
	if err != nil || parsed != (core.DebVersionParts{Epoch: "1", Upstream: "2.3", Revision: "4"}) {
		t.Errorf("ParseDebVersion = %+v, %v", parsed, err)
	}
	parsed, err = core.ParseDebVersion("2.3")
	if err != nil || parsed != (core.DebVersionParts{Epoch: "0", Upstream: "2.3", Revision: ""}) {
		t.Errorf("ParseDebVersion(2.3) = %+v, %v", parsed, err)
	}
	if _, err := core.ParseDebVersion("1.0_x"); err == nil {
		t.Error("ParseDebVersion(1.0_x) should fail")
	}
	sorted, err := core.SortDebVersions([]string{"1.0.109a", "1.0.109-1", "1.0.109", "1.0.10", "1.0.9", "1.0.109~beta"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1.0.9", "1.0.10", "1.0.109~beta", "1.0.109", "1.0.109-1", "1.0.109a"}
	if !reflect.DeepEqual(sorted, want) {
		t.Errorf("SortDebVersions = %v, want %v", sorted, want)
	}
	input := []string{"1.0.0", "0.9.0"}
	sorted, err = core.SortDebVersions(input)
	if err != nil || !reflect.DeepEqual(sorted, []string{"0.9.0", "1.0.0"}) || !reflect.DeepEqual(input, []string{"1.0.0", "0.9.0"}) {
		t.Errorf("SortDebVersions copy = %v, input %v, err %v", sorted, input, err)
	}
	if _, err := core.SortDebVersions([]string{"v1.0.0"}); err == nil {
		t.Error("SortDebVersions(v1.0.0) should fail")
	}
}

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
		if got := core.SubstitutePlaceholders(tc.template, tc.values); got != tc.want {
			t.Errorf("SubstitutePlaceholders(%q) = %q, want %q", tc.template, got, tc.want)
		}
	}
	if !core.HasPlaceholder("app-{version}.deb") || core.HasPlaceholder("fixed.deb") {
		t.Error("HasPlaceholder wrong")
	}
}

func TestRepoRootResolution(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packaging", "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Casks"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "packaging", "apps", "zed")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := core.ResolveRepo("", "", nested)
	if err != nil || repo.Root != root {
		t.Fatalf("ResolveRepo walk-up = %+v, %v; want %q", repo, err, root)
	}
	other := t.TempDir()
	if repo, err := core.ResolveRepo(other, "", nested); err != nil || repo.Root != other {
		t.Fatalf("ResolveRepo explicit = %+v, %v; want %q", repo, err, other)
	}
	if repo, err := core.ResolveRepo("", root, other); err != nil || repo.Root != root {
		t.Fatalf("ResolveRepo env = %+v, %v; want %q", repo, err, root)
	}
	if _, err := core.ResolveRepo("", "", other); err == nil {
		t.Error("ResolveRepo outside repo should fail")
	}
	if got, want := repo.DescriptorPath("zed", "apps"), filepath.Join(root, "packaging", "apps", "zed", "app.json"); got != want {
		t.Errorf("DescriptorPath = %q, want %q", got, want)
	}
	if got, want := repo.CaskPath("zed"), filepath.Join(root, "Casks", "zed.rb"); got != want {
		t.Errorf("CaskPath = %q, want %q", got, want)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "out.json")
	if err := core.WriteFileAtomic(file, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileAtomic(file, []byte("second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "second\n" {
		t.Fatalf("content = %q, %v", data, err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 644", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("leftover temp files: %v", entries)
	}
}
