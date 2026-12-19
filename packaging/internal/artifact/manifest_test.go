package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func manifestFor(version string) map[string]any {
	entry := func(name, sha string, size int) map[string]any {
		return map[string]any{
			"url":    "https://opencode.ai/files/bin/" + version + "/" + name,
			"sha256": sha,
			"size":   size,
		}
	}
	return map[string]any{
		"channel": "latest", "name": "desktop", "distribution": "opencode", "version": version,
		"metadata": map[string]any{
			"files": map[string]any{
				"opencode-desktop-linux-amd64.deb": entry("opencode-desktop-linux-amd64.deb", strings.Repeat("a", 64), 1000),
				"opencode-desktop-linux-arm64.deb": entry("opencode-desktop-linux-arm64.deb", strings.Repeat("b", 64), 2000),
			},
		},
	}
}

func manifestEntry(manifest map[string]any) map[string]any {
	metadata := manifest["metadata"].(map[string]any)
	files := metadata["files"].(map[string]any)
	return files["opencode-desktop-linux-amd64.deb"].(map[string]any)
}

func mutatedEntry(mutate func(entry map[string]any)) map[string]any {
	manifest := manifestFor("2.0.8")
	mutate(manifestEntry(manifest))
	return manifest
}

func TestSelectManifestAsset(t *testing.T) {
	hosts := []string{"opencode.ai"}
	selected, err := SelectManifestAsset(manifestFor("2.0.8"), "opencode-desktop-linux-arm64.deb", hosts, "2.0.8")
	if err != nil {
		t.Fatal(err)
	}
	if selected.Version != "2.0.8" || selected.Repository != "https://opencode.ai" || selected.RepositoryPath != "files/bin/2.0.8/opencode-desktop-linux-arm64.deb" {
		t.Errorf("selected = %+v", selected)
	}
	if selected.Asset.URL != "https://opencode.ai/files/bin/2.0.8/opencode-desktop-linux-arm64.deb" || selected.Asset.SHA256 != strings.Repeat("b", 64) || selected.Asset.Size != 2000 {
		t.Errorf("asset = %+v", selected.Asset)
	}

	_, err = SelectManifestAsset(manifestFor("2.0.8"), "opencode-desktop-linux-amd64.deb", hosts, "2.0.9")
	assertNotReady(t, err, "update manifest publishes 2.0.8; requested 2.0.9")

	_, err = SelectManifestAsset(manifestFor("2.0.8"), "nope.deb", hosts, "2.0.8")
	assertNotReady(t, err, "has no entry for nope.deb")

	for _, tc := range []struct {
		mutate func(map[string]any)
		want   string
	}{
		{func(entry map[string]any) { entry["url"] = "" }, "has no url"},
		{func(entry map[string]any) { entry["sha256"] = "" }, "has no sha256"},
		{func(entry map[string]any) { delete(entry, "size") }, "has no size"},
	} {
		_, err = SelectManifestAsset(mutatedEntry(tc.mutate), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8")
		assertNotReady(t, err, tc.want)
	}

	for _, body := range []any{"nope", []any{}} {
		if _, err := SelectManifestAsset(body, "a", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "not an object") {
			t.Errorf("non-object %v error = %v", body, err)
		}
	}
	if _, err := SelectManifestAsset(map[string]any{"version": 2}, "a", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "no sane version") {
		t.Errorf("version number error = %v", err)
	}
	if _, err := SelectManifestAsset(map[string]any{"version": "2.0.8"}, "a", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "no metadata object") {
		t.Errorf("metadata error = %v", err)
	}
	if _, err := SelectManifestAsset(map[string]any{"version": "2.0.8", "metadata": map[string]any{"files": []any{}}}, "a", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "no metadata.files map") {
		t.Errorf("files error = %v", err)
	}

	withURL := func(raw string) map[string]any {
		return mutatedEntry(func(entry map[string]any) { entry["url"] = raw })
	}
	if _, err := SelectManifestAsset(withURL("http://opencode.ai/files/bin/2.0.8/x.deb"), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "must be https") {
		t.Errorf("http url error = %v", err)
	}
	if _, err := SelectManifestAsset(withURL("https://opencode.ai/files/bin/2.0.8/x.deb?foo=1"), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "query or fragment") {
		t.Errorf("query url error = %v", err)
	}
	if _, err := SelectManifestAsset(withURL("https://evil.example.com/files/bin/2.0.8/x.deb"), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "Unexpected update manifest asset host") {
		t.Errorf("off-host url error = %v", err)
	}
	if _, err := SelectManifestAsset(withURL("https://opencode.ai/files/bin/2.0.9/x.deb"), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "does not carry version 2.0.8") {
		t.Errorf("versionless url error = %v", err)
	}
	if _, err := SelectManifestAsset(mutatedEntry(func(entry map[string]any) { entry["sha256"] = "zzz" }), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8"); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Errorf("bad digest error = %v", err)
	}
	for _, size := range []any{0, -1, 1.5} {
		_, err := SelectManifestAsset(mutatedEntry(func(entry map[string]any) { entry["size"] = size }), "opencode-desktop-linux-amd64.deb", hosts, "2.0.8")
		if err == nil || !strings.Contains(err.Error(), "not a sane byte count") {
			t.Errorf("size %v error = %v", size, err)
		}
	}
}

func TestManifestEndpointAndRedirect(t *testing.T) {
	normalized, err := ValidateManifestEndpoint("https://opencode.ai/update/api/latest/desktop/opencode/")
	if err != nil || normalized != "https://opencode.ai/update/api/latest/desktop/opencode" {
		t.Errorf("normalized = (%q, %v)", normalized, err)
	}
	for _, bad := range []string{"http://opencode.ai/x", "https://opencode.ai/x?y=1", "not a url"} {
		if _, err := ValidateManifestEndpoint(bad); err == nil {
			t.Errorf("bad endpoint %q accepted", bad)
		}
	}
	redirectClient := testClient(func(rawURL string) (*FetchResponse, error) {
		return responseForURL("https://evil.example/manifest.json", 200, []byte("{\"version\":\"1.0.0\"}")), nil
	})
	_, err = FetchManifest(redirectClient, "https://good.example/manifest.json")
	var guard *guard.GuardViolationError
	if !errors.As(err, &guard) {
		t.Errorf("redirect error = %v, want GuardViolationError", err)
	}
}

func TestResolveWithUpdateManifestNotReady(t *testing.T) {
	dir := t.TempDir()
	metadataPath := filepath.Join(dir, "metadata.json")
	client := testClient(func(rawURL string) (*FetchResponse, error) {
		return jsonResponseFor("https://opencode.ai/update/api/latest/desktop/opencode", manifestFor("2.0.8"))
	})
	outcome, err := ResolveWithUpdateManifest(client, &descriptor.UpdateManifestArtifact{
		Kind: "update-manifest", Repository: "https://opencode.ai/update/api/latest/desktop/opencode",
		PackageName: "opencode-desktop", AssetTemplate: "opencode-desktop-linux-{arch}.deb",
		DownloadHosts: []string{"opencode.ai"},
	}, ResolveRequest{Architecture: arch.Amd64, RequestedVersion: "2.0.9", OutputDir: dir, MetadataPath: metadataPath, MetadataOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != StatusNotReady {
		t.Errorf("status = %q, want not-ready", outcome.Status)
	}
	if _, err := os.Stat(metadataPath); !os.IsNotExist(err) {
		t.Errorf("metadata.json exists after not-ready")
	}
}

func TestJSONAssetSelectionAndResolve(t *testing.T) {
	artifact := &descriptor.JSONAssetArtifact{
		Kind: "json-asset", URL: "https://update.example/api/linux-x64/stable/latest",
		DownloadHosts: []string{"update.example", "download.example"},
		URLField:      "url", SHA256Field: "sha256hash", VersionField: "productVersion", PackageName: "code",
	}
	document := map[string]any{
		"productVersion": "1.146.0",
		"url":            "https://download.example/stable/1.146.0/code-stable-x64.tar.gz",
		"sha256hash":     strings.Repeat("a", 64),
	}
	selected, err := SelectJSONAsset(document, artifact, "1.146.0")
	if err != nil || selected.Version != "1.146.0" || selected.URL != document["url"] || selected.SHA256 != strings.Repeat("a", 64) {
		t.Errorf("selected = (%+v, %v)", selected, err)
	}
	_, err = SelectJSONAsset(document, artifact, "1.147.0")
	assertNotReady(t, err, "update document publishes 1.146.0; requested 1.147.0")
	if _, err := SelectJSONAsset(document, artifact, "../escape"); err == nil || !strings.Contains(err.Error(), "requested version") {
		t.Errorf("traversal version error = %v", err)
	}
	multiline := map[string]any{"productVersion": "1.146.0\nnext", "url": document["url"], "sha256hash": document["sha256hash"]}
	if _, err := SelectJSONAsset(multiline, artifact, "1.147.0"); err == nil || !strings.Contains(err.Error(), "newlines or NUL") {
		t.Errorf("multiline version error = %v", err)
	}
	outDir := t.TempDir()
	if _, err := ResolveWithJSONAsset(testClient(func(string) (*FetchResponse, error) {
		t.Error("invalid architecture reached fetch")
		return nil, nil
	}), artifact, ResolveRequest{Architecture: "amd64/../x", RequestedVersion: "1.146.0", OutputDir: outDir, MetadataPath: filepath.Join(outDir, "metadata.json"), MetadataOnly: true}); err == nil || !strings.Contains(err.Error(), "Unsupported architecture") {
		t.Errorf("invalid architecture error = %v", err)
	}

	for _, field := range []string{"productVersion", "url", "sha256hash"} {
		body := map[string]any{
			"productVersion": "1.146.0",
			"url":            "https://download.example/stable/1.146.0/code-stable-x64.tar.gz",
			"sha256hash":     strings.Repeat("a", 64),
		}
		delete(body, field)
		_, err := SelectJSONAsset(body, artifact, "1.146.0")
		assertNotReady(t, err, "has no "+field)
	}
	badDigest := map[string]any{"productVersion": "1.146.0", "url": "https://download.example/x", "sha256hash": "not-a-digest"}
	if _, err := SelectJSONAsset(badDigest, artifact, "1.146.0"); err == nil || !strings.Contains(err.Error(), "sha256hash") {
		t.Errorf("bad digest error = %v", err)
	}
	if _, err := SelectJSONAsset("nope", artifact, "1.146.0"); err == nil || !strings.Contains(err.Error(), "not an object") {
		t.Errorf("non-object error = %v", err)
	}

	payload := []byte("vscode tarball bytes")
	digest := SHA256Hex(payload)
	dir := t.TempDir()
	metadataPath := filepath.Join(dir, "metadata.json")
	client := testClient(func(rawURL string) (*FetchResponse, error) {
		if rawURL == artifact.URL {
			doc := map[string]any{
				"productVersion": "1.146.0",
				"url":            "https://download.example/stable/1.146.0/code-stable-x64.tar.gz",
				"sha256hash":     digest,
			}
			return jsonResponseFor(rawURL, doc)
		}
		return responseForURL(rawURL, 200, payload), nil
	})
	outcome, err := ResolveWithJSONAsset(client, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "1.146.0", OutputDir: dir, MetadataPath: metadataPath, MetadataOnly: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != StatusReady || outcome.Metadata.Version != "1.146.0" || outcome.Metadata.SHA256 != digest || outcome.Metadata.Size != int64(len(payload)) || outcome.Metadata.Path == nil {
		t.Errorf("outcome = %+v", outcome)
	}
	if outcome.Metadata.Path != nil {
		written, err := os.ReadFile(*outcome.Metadata.Path)
		if err != nil || string(written) != string(payload) {
			t.Errorf("payload file = (%q, %v)", written, err)
		}
	}

	behindDir := t.TempDir()
	behindMetadata := filepath.Join(behindDir, "metadata.json")
	behindClient := testClient(func(rawURL string) (*FetchResponse, error) {
		return jsonResponseFor(rawURL, map[string]any{"productVersion": "1.145.0", "url": "https://download.example/x", "sha256hash": digest})
	})
	behindOutcome, err := ResolveWithJSONAsset(behindClient, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "1.146.0", OutputDir: behindDir, MetadataPath: behindMetadata, MetadataOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if behindOutcome.Status != StatusNotReady || !strings.Contains(behindOutcome.Detail, "publishes 1.145.0; requested 1.146.0") {
		t.Errorf("behind outcome = %+v", behindOutcome)
	}
	if _, err := os.Stat(behindMetadata); !os.IsNotExist(err) {
		t.Errorf("metadata.json exists after not-ready")
	}
}
