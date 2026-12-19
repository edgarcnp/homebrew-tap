package artifact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func TestResolveWithRejectsMissingArtifact(t *testing.T) {
	if _, err := ResolveWith(nil, nil, ResolveRequest{}); err == nil || !strings.Contains(err.Error(), "Unsupported artifact kind: ") {
		t.Errorf("nil artifact error = %v", err)
	}
	var release *descriptor.GitHubReleaseArtifact
	if _, err := ResolveWith(nil, release, ResolveRequest{}); err == nil || !strings.Contains(err.Error(), "github-release artifact is missing") {
		t.Errorf("nil github-release error = %v", err)
	}
}

func TestPrepareOutputRejectsInvalidArchitectureAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	if _, err := PrepareOutput(ResolveRequest{Architecture: "amd64/../x", OutputDir: dir, MetadataPath: filepath.Join(dir, "metadata.json")}); err == nil || !strings.Contains(err.Error(), "Unsupported architecture") {
		t.Errorf("invalid architecture error = %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("invalid request created output entries: %v", entries)
	}
	outside := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareOutput(ResolveRequest{Architecture: arch.Amd64, OutputDir: dir, MetadataPath: filepath.Join(link, "metadata.json")}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlink metadata parent error = %v", err)
	}
}

func TestAssetExtensionPreservesCompoundTarballSuffixes(t *testing.T) {
	for pathname, want := range map[string]string{
		"https://example.com/code.tar.gz":  ".tar.gz",
		"https://example.com/code.tar.xz":  ".tar.xz",
		"https://example.com/code.tar.zst": ".tar.zst",
		"https://example.com/code.deb":     ".deb",
		"https://example.com/archive":      "",
		"https://example.com/.hidden":      "",
	} {
		if got := assetExtension(pathname); got != want {
			t.Errorf("assetExtension(%q) = %q, want %q", pathname, got, want)
		}
	}
}
