package metadata_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
)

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
	md, err := metadata.AssertMetadata(validMetadata(), "metadata")
	if err != nil {
		t.Fatal(err)
	}
	if got := metadata.MetadataURL(md); got != "https://packages.microsoft.com/repos/code/pool/main/c/code/code_1.137.0-1786487972_amd64.deb" {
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
		{"repositoryPath query", func(m map[string]any) { m["repositoryPath"] = "pool/a?b" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath fragment", func(m map[string]any) { m["repositoryPath"] = "pool/a#b" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath backslash", func(m map[string]any) { m["repositoryPath"] = "pool\\a" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath dot segment", func(m map[string]any) { m["repositoryPath"] = "pool/./a" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath empty segment", func(m map[string]any) { m["repositoryPath"] = "pool//a" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath encoded dot", func(m map[string]any) { m["repositoryPath"] = "pool/%2e%2e/a" }, "Unsafe metadata.repositoryPath"},
		{"repositoryPath encoded slash", func(m map[string]any) { m["repositoryPath"] = "pool/a%2fb" }, "Unsafe metadata.repositoryPath"},
		{"path newline", func(m map[string]any) { m["path"] = "/tmp/a\nversion=evil" }, "newlines or NUL"},
		{"repository http", func(m map[string]any) { m["repository"] = "http://example.com" }, "must be https"},
		{"version", func(m map[string]any) { m["version"] = "v1" }, "Invalid metadata.version"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := validMetadata()
			tc.mutate(raw)
			if _, err := metadata.AssertMetadata(raw, "metadata"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("AssertMetadata error = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := metadata.AssertMetadata("not an object", "metadata"); err == nil || !strings.Contains(err.Error(), "not an object") {
		t.Errorf("AssertMetadata non-object error = %v", err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "metadata.json")
	if err := metadata.WriteMetadata(file, md); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{
		"version": "1.137.0",
		"sha256":  strings.Repeat("a", 64),
		"url":     "https://packages.microsoft.com/repos/code/pool/main/c/code/code_1.137.0-1786487972_amd64.deb",
		"path":    "/tmp/code.deb",
	} {
		got, err := metadata.ReadMetadataField(file, field)
		if err != nil || got != want {
			t.Errorf("ReadMetadataField(%q) = %q, %v; want %q", field, got, err, want)
		}
	}
	if _, err := metadata.ReadMetadataField(file, "nope"); err == nil || !strings.Contains(err.Error(), "Unknown metadata field") {
		t.Errorf("unknown field error = %v", err)
	}
	nullPath := validMetadata()
	nullPath["path"] = nil
	mdNull, err := metadata.AssertMetadata(nullPath, "metadata")
	if err != nil {
		t.Fatal(err)
	}
	if err := metadata.WriteMetadata(file, mdNull); err != nil {
		t.Fatal(err)
	}
	if got, err := metadata.ReadMetadataField(file, "path"); err != nil || got != file {
		t.Errorf("null path field = %q, %v; want metadata path %q", got, err, file)
	}
	bad := md
	bad.RepositoryPath = ""
	badFile := filepath.Join(dir, "bad.json")
	if err := metadata.WriteMetadata(badFile, bad); err == nil || !strings.Contains(err.Error(), "repositoryPath") {
		t.Errorf("WriteMetadata invalid error = %v", err)
	}
	if _, err := os.Stat(badFile); !os.IsNotExist(err) {
		t.Errorf("WriteMetadata wrote invalid metadata: %v", err)
	}
	valid := validMetadata()
	valid["repositoryPath"] = "pool/a..b/code.deb"
	if _, err := metadata.AssertMetadata(valid, "metadata"); err != nil {
		t.Errorf("double-dot segment rejected: %v", err)
	}
	encoded, err := json.Marshal(validMetadata())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(encoded, []byte(" {}")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := metadata.ReadMetadata(file); err == nil || !strings.Contains(err.Error(), "trailing data") {
		t.Errorf("trailing data error = %v", err)
	}
}
