package artifact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func avakotFor(version string) map[string]any {
	return map[string]any{
		"version": version,
		"artifacts": map[string]any{
			"linux_x86_64_deb": map[string]any{
				"version": version,
				"url":     "https://api.avakot.org/lg/download/deb",
				"sha256":  strings.Repeat("c", 64),
			},
		},
	}
}

func avakotEntry(manifest map[string]any) map[string]any {
	artifacts := manifest["artifacts"].(map[string]any)
	return artifacts["linux_x86_64_deb"].(map[string]any)
}

func TestSelectAvakotAsset(t *testing.T) {
	hosts := []string{"api.avakot.org"}
	selected, err := SelectAvakotAsset(avakotFor("0.6.7"), "linux_x86_64_deb", hosts, "0.6.7")
	if err != nil {
		t.Fatal(err)
	}
	if selected.Version != "0.6.7" || selected.Repository != "https://api.avakot.org" || selected.RepositoryPath != "lg/download/deb" {
		t.Errorf("selected = %+v", selected)
	}
	if selected.Asset.URL != "https://api.avakot.org/lg/download/deb" || selected.Asset.SHA256 != strings.Repeat("c", 64) || selected.Asset.Size != nil {
		t.Errorf("asset = %+v", selected.Asset)
	}
	_, err = SelectAvakotAsset(avakotFor("0.6.8"), "linux_x86_64_deb", hosts, "0.6.7")
	assertNotReady(t, err, "publishes 0.6.8; requested 0.6.7")

	for _, body := range []any{"nope", map[string]any{"version": 2}, map[string]any{"version": "0.6.7"}} {
		if _, err := SelectAvakotAsset(body, "a", hosts, "0.6.7"); err == nil {
			t.Errorf("bad body %v accepted", body)
		}
	}
	alias := avakotFor("0.6.7")
	delete(avakotEntry(alias), "sha256")
	avakotEntry(alias)["deb_sha256"] = strings.Repeat("d", 64)
	selected, err = SelectAvakotAsset(alias, "linux_x86_64_deb", hosts, "0.6.7")
	if err != nil || selected.Asset.SHA256 != strings.Repeat("d", 64) {
		t.Errorf("alias = (%+v, %v)", selected, err)
	}

	mismatch := avakotFor("0.6.7")
	avakotEntry(mismatch)["version"] = "0.6.6"
	if _, err := SelectAvakotAsset(mismatch, "linux_x86_64_deb", hosts, "0.6.7"); err == nil || !strings.Contains(err.Error(), "does not match 0.6.7") {
		t.Errorf("entry version error = %v", err)
	}
	if _, err := SelectAvakotAsset(avakotFor("0.6.7"), "linux_x86_64_appimage", hosts, "0.6.7"); err == nil || !strings.Contains(err.Error(), "no entry for linux_x86_64_appimage") {
		t.Errorf("missing entry error = %v", err)
	}
	noDigest := avakotFor("0.6.7")
	delete(avakotEntry(noDigest), "sha256")
	assertNotReady(t, func() error { _, err := SelectAvakotAsset(noDigest, "linux_x86_64_deb", hosts, "0.6.7"); return err }(), "has no sha256")
	offHost := avakotFor("0.6.7")
	avakotEntry(offHost)["url"] = "https://evil.example.com/lg/download/deb"
	if _, err := SelectAvakotAsset(offHost, "linux_x86_64_deb", hosts, "0.6.7"); err == nil || !strings.Contains(err.Error(), "Unexpected update manifest asset host") {
		t.Errorf("off-host error = %v", err)
	}
}

func TestResolveWithAvakot(t *testing.T) {
	artifact := &descriptor.AvakotArtifact{
		Kind: "avakot", Repository: "https://api.avakot.org/lg/manifest.json",
		PackageName: "little-genius", AssetTemplate: "linux_x86_64_deb",
		DownloadHosts: []string{"api.avakot.org"},
	}
	behindDir := t.TempDir()
	behindMetadata := filepath.Join(behindDir, "metadata.json")
	behindClient := testClient(func(rawURL string) (*FetchResponse, error) {
		return jsonResponseFor("https://api.avakot.org/lg/manifest.json", avakotFor("0.6.8"))
	})
	behind, err := ResolveWithAvakot(behindClient, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "0.6.7", OutputDir: behindDir, MetadataPath: behindMetadata, MetadataOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if behind.Status != StatusNotReady {
		t.Errorf("behind status = %q, want not-ready", behind.Status)
	}
	if _, err := os.Stat(behindMetadata); !os.IsNotExist(err) {
		t.Errorf("metadata.json exists after not-ready")
	}

	payload := []byte("deb payload")
	digest := SHA256Hex(payload)
	manifest := avakotFor("0.6.7")
	avakotEntry(manifest)["sha256"] = digest
	client := testClient(func(rawURL string) (*FetchResponse, error) {
		if rawURL == "https://api.avakot.org/lg/manifest.json" {
			return jsonResponseFor(rawURL, manifest)
		}
		return responseForURL(rawURL, 200, payload), nil
	})
	dir := t.TempDir()
	metadataPath := filepath.Join(dir, "metadata.json")
	outcome, err := ResolveWithAvakot(client, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "0.6.7", OutputDir: dir, MetadataPath: metadataPath, MetadataOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != StatusReady || outcome.Metadata.SHA256 != digest || outcome.Metadata.Size != int64(len(payload)) || outcome.Metadata.Path != nil {
		t.Errorf("outcome = %+v", outcome)
	}
	if _, err := os.Stat(metadataPath); err != nil {
		t.Errorf("metadata.json missing: %v", err)
	}
}
