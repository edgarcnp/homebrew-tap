package artifact

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

func testClient(route func(rawURL string) (*FetchResponse, error)) *Client {
	return &Client{
		Fetch: func(rawURL string, options FetchOptions) (*FetchResponse, error) {
			return route(rawURL)
		},
		Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
	}
}

func jsonResponseFor(rawURL string, value any) (*FetchResponse, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return responseForURL(rawURL, 200, data), nil
}

func assertNotReady(t *testing.T, err error, substr string) {
	t.Helper()
	var notReady *NotReadyError
	if !errors.As(err, &notReady) {
		t.Fatalf("error = %v, want NotReadyError", err)
	}
	if !strings.Contains(notReady.Message, substr) {
		t.Errorf("not-ready message = %q, want substring %q", notReady.Message, substr)
	}
}

func TestGitHubReleaseHelpers(t *testing.T) {
	normalized, err := AssertRepositoryURL("https://api.github.com/repos/anomalyco/opencode/")
	if err != nil || normalized != "https://api.github.com/repos/anomalyco/opencode" {
		t.Errorf("normalized = (%q, %v)", normalized, err)
	}
	for _, bad := range []string{"https://github.com/a/b", "https://api.github.com/repos/a"} {
		if _, err := AssertRepositoryURL(bad); err == nil || !strings.Contains(err.Error(), "Unsafe GitHub API repository") {
			t.Errorf("bad repository %q error = %v", bad, err)
		}
	}
	version, err := NormalizeTagVersion("v1.18.30")
	if err != nil || version != "1.18.30" {
		t.Errorf("tag version = (%q, %v)", version, err)
	}
	if _, err := NormalizeTagVersion("v../etc"); err == nil || !strings.Contains(err.Error(), "release tag version") {
		t.Errorf("bad tag error = %v", err)
	}
	digest, err := ParseSHA256Digest("sha256:" + strings.Repeat("A", 64))
	if err != nil || digest != strings.Repeat("a", 64) {
		t.Errorf("digest = (%q, %v)", digest, err)
	}
	if _, err := ParseSHA256Digest("md5:abc"); err == nil || !strings.Contains(err.Error(), "not a sha256 digest") {
		t.Errorf("bad digest error = %v", err)
	}
	if !IsAppImageAsset("WFHelper-2.1.0.AppImage") || IsAppImageAsset("opencode-desktop-linux-amd64.deb") {
		t.Error("IsAppImageAsset mismatch")
	}
	if UpdateYMLName(arch.Amd64) != "latest-linux.yml" || UpdateYMLName(arch.Arm64) != "latest-linux-arm64.yml" {
		t.Error("UpdateYMLName mismatch")
	}
	extensions := map[string]string{
		"zed-linux-x86_64.tar.gz":               ".tar.gz",
		"firefox-160.0.tar.xz":                  ".tar.xz",
		"bundle-linux-x64-0.4.0.tar.zst":        ".tar.zst",
		"example-app_1.0.0_amd64.deb":           ".deb",
		"WFHelper-2.1.0.AppImage":               ".AppImage",
		"MapleMonoNormalNL-NFMono-unhinted.zip": ".zip",
	}
	for name, want := range extensions {
		got, err := PayloadExtension(name)
		if err != nil || got != want {
			t.Errorf("PayloadExtension(%q) = (%q, %v), want %q", name, got, err, want)
		}
	}
	if _, err := PayloadExtension("zed-linux-x86_64.rpm"); err == nil || !strings.Contains(err.Error(), "not a .deb, .AppImage, tarball or .zip payload") {
		t.Errorf("unsupported payload error = %v", err)
	}
}

func TestSelectRelease(t *testing.T) {
	assets := func(digest string, size int) []any {
		return []any{map[string]any{"name": "zed-linux-x86_64.tar.gz", "digest": "sha256:" + digest, "size": size}}
	}
	releases := []any{
		map[string]any{"tag_name": "v1.29.1-pre", "draft": false, "prerelease": true, "assets": assets(strings.Repeat("b", 64), 90)},
		map[string]any{"tag_name": "v1.28.1", "draft": false, "prerelease": false, "assets": assets(strings.Repeat("a", 64), 90705601)},
		map[string]any{"tag_name": "v1.27.0", "draft": false, "prerelease": false, "assets": assets(strings.Repeat("c", 64), 90705601)},
	}
	client := testClient(func(rawURL string) (*FetchResponse, error) { return jsonResponseFor(rawURL, releases) })
	selected, err := SelectRelease(client, "https://api.github.com/repos/zed-industries/zed", "zed-linux-{appimage_arch}.tar.gz", "v", "1.27.0", arch.Amd64, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Tag != "v1.27.0" || selected.Version != "1.27.0" || selected.Asset.Name != "zed-linux-x86_64.tar.gz" || selected.Asset.Digest != strings.Repeat("c", 64) {
		t.Errorf("selection = %+v", selected)
	}

	noReleaseClient := testClient(func(rawURL string) (*FetchResponse, error) {
		return jsonResponseFor(rawURL, []any{map[string]any{"tag_name": "v1.28.1", "draft": false, "prerelease": false, "assets": []any{}}})
	})
	_, err = SelectRelease(noReleaseClient, "https://api.github.com/repos/zed-industries/zed", "zed-linux-{appimage_arch}.tar.gz", "v", "1.29.0", arch.Amd64, "", false)
	assertNotReady(t, err, "no published release carries v1.29.0")

	badDigestClient := testClient(func(rawURL string) (*FetchResponse, error) {
		return jsonResponseFor(rawURL, []any{map[string]any{
			"tag_name": "v1.28.1", "draft": false, "prerelease": false,
			"assets": []any{map[string]any{"name": "zed-linux-x86_64.tar.gz", "digest": "no-digest", "size": 10}},
		}})
	})
	_, err = SelectRelease(badDigestClient, "https://api.github.com/repos/zed-industries/zed", "zed-linux-{appimage_arch}.tar.gz", "v", "1.28.1", arch.Amd64, "", false)
	assertNotReady(t, err, "has no zed-linux-x86_64.tar.gz with a SHA-256 digest")
	doubleVClient := testClient(func(rawURL string) (*FetchResponse, error) {
		return jsonResponseFor(rawURL, []any{map[string]any{
			"tag_name": "vv1.28.1", "draft": false, "prerelease": false,
			"assets": assets(strings.Repeat("a", 64), 10),
		}})
	})
	_, err = SelectRelease(doubleVClient, "https://api.github.com/repos/zed-industries/zed", "zed-linux-{appimage_arch}.tar.gz", "v", "1.28.1", arch.Amd64, "", false)
	assertNotReady(t, err, "no published release carries v1.28.1")
}

func TestFetchReleaseListPagination(t *testing.T) {
	urls := []string{}
	page := func(count int) []any {
		items := make([]any, 0, count)
		for index := 0; index < count; index++ {
			items = append(items, map[string]any{"tag_name": "t" + jsString(index), "draft": false, "prerelease": false, "assets": []any{}})
		}
		return items
	}
	client := testClient(func(rawURL string) (*FetchResponse, error) {
		urls = append(urls, rawURL)
		if strings.Contains(rawURL, "page=2") {
			return jsonResponseFor(rawURL, page(2))
		}
		return jsonResponseFor(rawURL, page(100))
	})
	releases, err := FetchReleaseList(client, "https://api.github.com/repos/o/r", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 102 {
		t.Errorf("releases = %d, want 102", len(releases))
	}
	if len(urls) < 2 || !strings.Contains(urls[1], "page=2") {
		t.Errorf("urls = %v", urls)
	}
}

func TestResolveWithGitHubRelease(t *testing.T) {
	emptyClient := testClient(func(rawURL string) (*FetchResponse, error) { return jsonResponseFor(rawURL, []any{}) })
	dir := t.TempDir()
	metadataPath := filepath.Join(dir, "metadata.json")
	outcome, err := ResolveWithGitHubRelease(emptyClient, &descriptor.GitHubReleaseArtifact{
		Kind: "github-release", Repository: "https://api.github.com/repos/zed-industries/zed",
		PackageName: "zed", TagPrefix: "v", AssetNameTemplate: "zed-linux-{appimage_arch}.tar.gz",
	}, ResolveRequest{Architecture: arch.Amd64, RequestedVersion: "9.9.9", OutputDir: dir, MetadataPath: metadataPath, MetadataOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != StatusNotReady {
		t.Errorf("status = %q, want not-ready", outcome.Status)
	}
	if _, err := os.Stat(metadataPath); !os.IsNotExist(err) {
		t.Errorf("metadata.json exists after not-ready")
	}

	payload := []byte("amd64 payload bytes")
	digest := SHA256Hex(payload)
	size := len(payload)
	ymlBody := strings.Join([]string{
		"version: 1.0.0",
		"files:",
		"  - url: zed-linux-x86_64.AppImage",
		"    sha512: " + base64.StdEncoding.EncodeToString(SHA512Digest(payload)),
		"    size: " + jsString(size),
		"path: zed-linux-x86_64.AppImage",
		"sha512: " + base64.StdEncoding.EncodeToString(SHA512Digest(payload)),
	}, "\n") + "\n"
	appImageClient := testClient(func(rawURL string) (*FetchResponse, error) {
		if strings.Contains(rawURL, "/releases?") {
			return jsonResponseFor(rawURL, []any{map[string]any{
				"tag_name": "v1.0.0", "draft": false, "prerelease": false,
				"assets": []any{map[string]any{
					"name": "zed-linux-x86_64.AppImage", "digest": "sha256:" + digest, "size": size,
				}},
			}})
		}
		if strings.HasSuffix(rawURL, "latest-linux.yml") {
			return responseForURL(rawURL, 200, []byte(ymlBody)), nil
		}
		return responseForURL(rawURL, 200, payload), nil
	})
	dir2 := t.TempDir()
	metadata2 := filepath.Join(dir2, "metadata.json")
	outcome, err = ResolveWithGitHubRelease(appImageClient, &descriptor.GitHubReleaseArtifact{
		Kind: "github-release", Repository: "https://api.github.com/repos/o/r",
		PackageName: "zed", TagPrefix: "v", AssetNameTemplate: "zed-linux-{appimage_arch}.AppImage",
	}, ResolveRequest{Architecture: arch.Amd64, RequestedVersion: "1.0.0", OutputDir: dir2, MetadataPath: metadata2, MetadataOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != StatusReady || outcome.Metadata.SHA256 != digest || outcome.Metadata.Size != int64(size) || outcome.Metadata.Path != nil {
		t.Errorf("outcome = %+v", outcome)
	}
}

func TestParseUpdateYML(t *testing.T) {
	sha512 := strings.Repeat("A", 86) + "=="
	body := strings.Join([]string{
		"version: 0.0.109",
		"files:",
		"  - url: ExampleApp-0.0.109-linux-x86_64.AppImage",
		"    sha512: " + sha512,
		"    size: 1234567",
		"path: ExampleApp-0.0.109-linux-x86_64.AppImage",
		"sha512: " + sha512,
		"releaseDate: '2026-09-12T00:00:00.000Z'",
	}, "\n") + "\n"
	parsed, err := ParseUpdateYML(body, "0.0.109", "ExampleApp-0.0.109-linux-x86_64.AppImage")
	if err != nil || parsed.SHA512 != sha512 || parsed.Size != 1234567 {
		t.Errorf("parsed = (%+v, %v)", parsed, err)
	}
	if _, err := ParseUpdateYML(body, "0.0.110", "ExampleApp-0.0.109-linux-x86_64.AppImage"); err == nil || !strings.Contains(err.Error(), "does not match tag version") {
		t.Errorf("version mismatch error = %v", err)
	}
	if _, err := ParseUpdateYML(body, "0.0.109", "Other.AppImage"); err == nil || !strings.Contains(err.Error(), "does not match expected") {
		t.Errorf("asset mismatch error = %v", err)
	}
	if _, err := ParseUpdateYML(strings.Replace(body, "size: 1234567", "size: 0", 1), "0.0.109", "ExampleApp-0.0.109-linux-x86_64.AppImage"); err == nil || !strings.Contains(err.Error(), "not a sane byte count") {
		t.Errorf("size error = %v", err)
	}
	if _, err := ParseUpdateYML("version: 1.0.0\n", "1.0.0", "x"); err == nil || !strings.Contains(err.Error(), "missing path") {
		t.Errorf("missing path error = %v", err)
	}
	conflictCases := []struct {
		name    string
		body    string
		version string
		asset   string
	}{
		{"version", body, "0.0.110", "ExampleApp-0.0.109-linux-x86_64.AppImage"},
		{"asset", body, "0.0.109", "Other.AppImage"},
		{"sha512 mismatch", strings.Replace(body, "sha512: "+sha512+"\nreleaseDate", "sha512: "+strings.Repeat("B", 86)+"==\nreleaseDate", 1), "0.0.109", "ExampleApp-0.0.109-linux-x86_64.AppImage"},
		{"sha512 odd length", strings.ReplaceAll(body, sha512, strings.Repeat("A", 87)+"="), "0.0.109", "ExampleApp-0.0.109-linux-x86_64.AppImage"},
		{"size", strings.Replace(body, "size: 1234567", "size: 0", 1), "0.0.109", "ExampleApp-0.0.109-linux-x86_64.AppImage"},
		{"missing path", "version: 1.0.0\n", "1.0.0", "x"},
	}
	for _, tc := range conflictCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseUpdateYML(tc.body, tc.version, tc.asset)
			var conflict *UpstreamConflictError
			if !errors.As(err, &conflict) {
				t.Fatalf("error = %v, want UpstreamConflictError", err)
			}
		})
	}
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	return testutil.RepoRoot(t)
}

func TestMozillaReleaseSignature(t *testing.T) {
	root := repoRootForTest(t)
	keyPath := filepath.Join(root, "packaging", "apps", "firefox", "assets", "mozilla-release-key.asc")
	if err := VerifySigningKey(keyPath, "14F26682D0916CDD81E37B6D61B7B526D98F0353"); err != nil {
		t.Errorf("verify signing key = %v", err)
	}
	if err := VerifySigningKey(keyPath, strings.Repeat("0", 40)); err == nil || !strings.Contains(err.Error(), "does not contain expected fingerprint") {
		t.Errorf("wrong fingerprint error = %v", err)
	}
	fixtureDir := filepath.Join(root, "packaging", "internal", "artifact", "testdata", "signature")
	dir := t.TempDir()
	payload := filepath.Join(dir, "payload.bin")
	tampered := filepath.Join(dir, "tampered.bin")
	payloadBytes, err := os.ReadFile(filepath.Join(fixtureDir, "payload.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, payloadBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tampered, []byte("tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	signature := filepath.Join(fixtureDir, "payload.txt.asc")
	fixtureKey := filepath.Join(fixtureDir, "release-key.asc")
	fingerprint := "9351B820E807156EE0C353206A221A69B06098C8"
	if err := VerifyDetachedSignature(payload, signature, fixtureKey, fingerprint, dir); err != nil {
		t.Errorf("verify detached signature = %v", err)
	}
	if err := VerifyDetachedSignature(tampered, signature, fixtureKey, fingerprint, dir); err == nil || !strings.Contains(err.Error(), "signature verification failed") {
		t.Errorf("tampered signature error = %v", err)
	}
	firstKey, err := os.ReadFile(fixtureKey)
	if err != nil {
		t.Fatal(err)
	}
	secondKey, err := os.ReadFile(filepath.Join(fixtureDir, "second-key.asc"))
	if err != nil {
		t.Fatal(err)
	}
	combinedKey := filepath.Join(dir, "combined-key.asc")
	if err := os.WriteFile(combinedKey, append(append([]byte{}, firstKey...), secondKey...), 0o600); err != nil {
		t.Fatal(err)
	}
	secondSignature := filepath.Join(fixtureDir, "payload-second.txt.asc")
	if err := VerifyDetachedSignature(payload, secondSignature, combinedKey, fingerprint, dir); err == nil {
		t.Errorf("signature by another key in the bundled key file verified for pinned fingerprint")
	}
	if err := VerifyDetachedSignature(payload, secondSignature, combinedKey, "4C9845764808778785F28FF39AEC35D9C173404B", dir); err != nil {
		t.Errorf("signature by second pinned key = %v", err)
	}
}

func TestResolveWithMozillaRelease(t *testing.T) {
	root := repoRootForTest(t)
	fixtureDir := filepath.Join(root, "packaging", "internal", "artifact", "testdata", "signature")
	payloadBytes, err := os.ReadFile(filepath.Join(fixtureDir, "payload.txt"))
	if err != nil {
		t.Fatal(err)
	}
	signatureBytes, err := os.ReadFile(filepath.Join(fixtureDir, "payload.txt.asc"))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &descriptor.MozillaReleaseArtifact{
		Kind: "mozilla-release", URLTemplate: "https://ftp.mozilla.org/firefox/{version}/payload.txt",
		SignatureTemplate: "{url}.asc", PackageName: "firefox",
		Fingerprint: "9351B820E807156EE0C353206A221A69B06098C8",
		KeyPath:     "packaging/internal/artifact/testdata/signature/release-key.asc",
	}
	client := testClient(func(rawURL string) (*FetchResponse, error) {
		if strings.HasSuffix(rawURL, ".asc") {
			return responseForURL(rawURL, 200, signatureBytes), nil
		}
		return responseForURL(rawURL, 200, payloadBytes), nil
	})
	dir := t.TempDir()
	metadataPath := filepath.Join(dir, "metadata.json")
	outcome, err := ResolveWithMozillaRelease(client, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "160.0", OutputDir: dir, MetadataPath: metadataPath, MetadataOnly: true, RepoRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != StatusReady || outcome.Metadata.Version != "160.0" || outcome.Metadata.Size != int64(len(payloadBytes)) || outcome.Metadata.Path != nil || outcome.Metadata.RepositoryPath != "firefox/160.0/payload.txt" {
		t.Errorf("outcome = %+v", outcome)
	}

	missingClient := testClient(func(rawURL string) (*FetchResponse, error) {
		if strings.HasSuffix(rawURL, ".asc") {
			return responseForURL(rawURL, 404, []byte("not found")), nil
		}
		return responseForURL(rawURL, 200, payloadBytes), nil
	})
	missingDir := t.TempDir()
	missingMetadata := filepath.Join(missingDir, "metadata.json")
	missing, err := ResolveWithMozillaRelease(missingClient, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "160.0", OutputDir: missingDir, MetadataPath: missingMetadata, MetadataOnly: true, RepoRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	if missing.Status != StatusNotReady {
		t.Errorf("missing status = %q, want not-ready", missing.Status)
	}
	if _, err := os.Stat(missingMetadata); !os.IsNotExist(err) {
		t.Errorf("metadata.json exists after not-ready")
	}

	tamperedClient := testClient(func(rawURL string) (*FetchResponse, error) {
		if strings.HasSuffix(rawURL, ".asc") {
			return responseForURL(rawURL, 200, signatureBytes), nil
		}
		return responseForURL(rawURL, 200, []byte("tampered\n")), nil
	})
	tamperedDir := t.TempDir()
	tamperedMetadata := filepath.Join(tamperedDir, "metadata.json")
	failed, err := ResolveWithMozillaRelease(tamperedClient, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "160.0", OutputDir: tamperedDir, MetadataPath: tamperedMetadata, MetadataOnly: true, RepoRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != StatusNotReady || !strings.Contains(failed.Detail, "signature verification failed") {
		t.Errorf("tampered outcome = %+v", failed)
	}
	if _, err := os.Stat(tamperedMetadata); !os.IsNotExist(err) {
		t.Errorf("metadata.json exists after failed verification")
	}
	if entries, readErr := os.ReadDir(tamperedDir); readErr != nil || len(entries) != 0 {
		t.Errorf("tampered output dir = (%v, %v), want empty", entries, readErr)
	}
	if entries, readErr := os.ReadDir(dir); readErr != nil || len(entries) != 1 || entries[0].Name() != "metadata.json" {
		t.Errorf("metadata-only output dir = (%v, %v), want only metadata.json", entries, readErr)
	}

	traversalDir := t.TempDir()
	traversalMetadata := filepath.Join(traversalDir, "metadata.json")
	if _, err := ResolveWithMozillaRelease(client, artifact, ResolveRequest{
		Architecture: arch.Amd64, RequestedVersion: "../escape", OutputDir: traversalDir, MetadataPath: traversalMetadata, RepoRoot: root,
	}); err == nil || !strings.Contains(err.Error(), "requested version") {
		t.Errorf("traversal version error = %v", err)
	}
	if entries, readErr := os.ReadDir(traversalDir); readErr != nil || len(entries) != 0 {
		t.Errorf("traversal output dir = (%v, %v), want empty", entries, readErr)
	}

	if _, err := ResolveKeyPath(root, "../escape"); err == nil || !strings.Contains(err.Error(), "inside the tap repository") {
		t.Errorf("escape key path error = %v", err)
	}
	linkRepo := t.TempDir()
	linkDir := filepath.Join(linkRepo, "keys")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideKey := filepath.Join(t.TempDir(), "key.asc")
	if err := os.WriteFile(outsideKey, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideKey, filepath.Join(linkDir, "key.asc")); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveKeyPath(linkRepo, "keys/key.asc"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlink key path error = %v", err)
	}
}

func TestRunExternalStripsTokens(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret-gh")
	t.Setenv("GITHUB_TOKEN", "secret-github")
	stdout, _, err := runExternal(time.Second, "env", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(stdout), "\n") {
		if strings.HasPrefix(line, "GH_TOKEN=") || strings.HasPrefix(line, "GITHUB_TOKEN=") {
			t.Errorf("child environment leaked %q", line)
		}
	}
}
