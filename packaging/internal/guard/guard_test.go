package guard_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func TestGuards(t *testing.T) {
	if _, err := guard.SingleLine("ok", "value"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"bad\nnext", "bad\rnext", "bad\x00"} {
		if _, err := guard.SingleLine(bad, "value"); err == nil || !strings.Contains(err.Error(), "newlines or NUL") {
			t.Errorf("SingleLine(%q) error = %v", bad, err)
		}
	}
	u, err := guard.AssertHTTPSURL("https://example.com/x", "url")
	if err != nil || u.Hostname() != "example.com" {
		t.Fatalf("AssertHTTPSURL = %v, %v", u, err)
	}
	for raw, want := range map[string]string{
		"http://example.com/x":           "must be https",
		"https://example.com/x?y=1":      "query or fragment",
		"https://example.com/x?":         "query or fragment",
		"https://example.com/x#y":        "query or fragment",
		"https://user:pass@example.com/": "user info",
		"not a url":                      "Invalid url",
	} {
		if _, err := guard.AssertHTTPSURL(raw, "url"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("AssertHTTPSURL(%q) error = %v, want %q", raw, err, want)
		}
	}
	parent := t.TempDir()
	inside := filepath.Join(parent, "meta.json")
	if got, err := guard.Inside(inside, parent, "metadataPath"); err != nil || got != inside {
		t.Errorf("Inside valid = %q, %v", got, err)
	}
	for _, bad := range []string{filepath.Join(parent, "..", "etc", "passwd"), "/etc/passwd"} {
		if _, err := guard.Inside(bad, parent, "metadataPath"); err == nil || !strings.Contains(err.Error(), "must be inside") {
			t.Errorf("Inside(%q) error = %v", bad, err)
		}
	}
	if _, err := guard.Inside(parent, parent, "metadataPath"); err == nil || !strings.Contains(err.Error(), "not the directory itself") {
		t.Errorf("Inside(parent) error = %v", err)
	}
	symlinkParent := t.TempDir()
	external := t.TempDir()
	linkDir := filepath.Join(symlinkParent, "link")
	if err := os.Symlink(external, linkDir); err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Inside(filepath.Join(linkDir, "meta.json"), symlinkParent, "metadataPath"); err == nil || !strings.Contains(err.Error(), "contains a symlink") {
		t.Errorf("Inside symlink parent error = %v", err)
	}
	linkFile := filepath.Join(symlinkParent, "meta.json")
	if err := os.Symlink(filepath.Join(external, "meta.json"), linkFile); err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Inside(linkFile, symlinkParent, "metadataPath"); err == nil || !strings.Contains(err.Error(), "contains a symlink") {
		t.Errorf("Inside symlink child error = %v", err)
	}
	if err := guard.SameLength("abc", "xyz", "patch"); err != nil {
		t.Fatal(err)
	}
	if err := guard.SameLength("abc", "xy", "patch"); err == nil || !strings.Contains(err.Error(), "length mismatch") {
		t.Errorf("SameLength error = %v", err)
	}
	if err := guard.SameLength("é", "x", "patch"); err == nil || !strings.Contains(err.Error(), "length mismatch") {
		t.Errorf("SameLength multibyte error = %v", err)
	}
	allowedHosts := []string{"github.com", "github-releases.githubusercontent.com", "release-assets.githubusercontent.com"}
	for _, host := range allowedHosts[1:] {
		found := false
		for _, h := range guard.GitHubAssetHosts {
			if h == host {
				found = true
			}
		}
		if !found {
			t.Errorf("GitHubAssetHosts missing %s", host)
		}
	}
	evil, _ := guard.AssertHTTPSURL("https://evil.example/asset", "url")
	err = guard.HostAllowed(evil, guard.GitHubAssetHosts, "download")
	var guardErr *guard.GuardViolationError
	if !errors.As(err, &guardErr) || !strings.Contains(err.Error(), "Unexpected download host (evil.example)") {
		t.Errorf("HostAllowed error = %v", err)
	}
	if err := guard.HostAllowed(evil, []string{"evil.example"}, "download"); err != nil {
		t.Errorf("HostAllowed allowed = %v", err)
	}
	ported, _ := guard.AssertHTTPSURL("https://evil.example:8443/x", "url")
	if err := guard.HostAllowed(ported, []string{"evil.example"}, "download"); err == nil || !strings.Contains(err.Error(), "evil.example:8443") {
		t.Errorf("HostAllowed port error = %v", err)
	}
	if got, err := guard.PositiveSize(10, 100, "size"); err != nil || got != 10 {
		t.Errorf("PositiveSize valid = %d, %v", got, err)
	}
	for _, bad := range []int64{0, 101, -1} {
		if _, err := guard.PositiveSize(bad, 100, "size"); err == nil || !strings.Contains(err.Error(), "not a sane byte count") {
			t.Errorf("PositiveSize(%d) error = %v", bad, err)
		}
	}
	if got, err := guard.SHA256Hex(strings.Repeat("a", 64), "sha256"); err != nil || got != strings.Repeat("a", 64) {
		t.Errorf("SHA256Hex valid = %q, %v", got, err)
	}
	if _, err := guard.SHA256Hex("abc", "sha256"); err == nil || !strings.Contains(err.Error(), "Invalid sha256") {
		t.Errorf("SHA256Hex bad error = %v", err)
	}
	if err := guard.Matches("v1.2.3", guard.SafeReference, "tag"); err != nil {
		t.Errorf("Matches valid = %v", err)
	}
}

func TestTokenFreeEnvStripsCredentialsAndWorkflowControls(t *testing.T) {
	environ := []string{
		"PATH=/usr/bin",
		"GH_TOKEN=gh",
		"GITHUB_TOKEN=github",
		"GH_ENTERPRISE_TOKEN=enterprise",
		"GITHUB_ENTERPRISE_TOKEN=github-enterprise",
		"gh_token=lowercase",
		"ACTIONS_RUNTIME_TOKEN=runtime",
		"ACTIONS_ID_TOKEN_REQUEST_URL=https://example.invalid",
		"GITHUB_ENV=/tmp/env",
		"GITHUB_OUTPUT=/tmp/output",
		"GITHUB_PATH=/tmp/path",
		"GITHUB_STEP_SUMMARY=/tmp/summary",
		"HOME=/home/builder",
	}
	got := guard.TokenFreeEnv(environ)
	if len(got) != 2 || got[0] != "PATH=/usr/bin" || got[1] != "HOME=/home/builder" {
		t.Errorf("TokenFreeEnv = %v", got)
	}
}
