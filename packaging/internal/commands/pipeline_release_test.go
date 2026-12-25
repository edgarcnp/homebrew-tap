package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func TestReleasePruneCommand(t *testing.T) {
	code, stdout, stderr := runCommand(t,
		"release-prune", "--prefix", "vscode-v", "--keep", "2",
		"vscode-v1.9.0", "vscode-v1.137.0", "vscode-v1.10.0",
	)
	if code != 0 || stdout != "1.9.0\n" || stderr != "[INFO] retaining the newest 2; pruning 1 of 3 release(s)\n" {
		t.Errorf("prune = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "release-prune", "--prefix", "vscode-v", "--keep", "0", "vscode-v1.0.0")
	if code != 0 || stdout != "1.0.0\n" || stderr != "[INFO] retaining the newest 0; pruning 1 of 1 release(s)\n" {
		t.Errorf("prune keep 0 = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "release-prune", "--prefix", "vscode-v", "--keep", "-1", "vscode-v1.0.0")
	if code != 2 || stdout != "" || stderr != "ERROR: --keep must be a non-negative integer\n" {
		t.Errorf("prune keep -1 = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "release-prune", "--prefix", "vscode-v", "--keep", "1", "vscode-v")
	if code != 1 || stdout != "" || stderr != "ERROR: release tag vscode-v has an empty version\n" {
		t.Errorf("prune empty version = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestReleasePruneKeepFitsPlatformInt(t *testing.T) {
	code, stdout, stderr := runCommand(t, "release-prune", "--prefix", "vscode-v", "--keep", "4294967296", "vscode-v1.0.0")
	if strconv.IntSize == 32 {
		if code != 2 || stdout != "" || stderr != "ERROR: --keep must be a non-negative integer\n" {
			t.Errorf("prune keep 2^32 = (%d, %q, %q), want usage error", code, stdout, stderr)
		}
		return
	}
	if code != 0 || stdout != "" || stderr != "[INFO] retaining the newest 4294967296; pruning 0 of 1 release(s)\n" {
		t.Errorf("prune keep 2^32 = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestReleaseCleanupCommand(t *testing.T) {
	code, stdout, stderr := runCommand(t,
		"release-cleanup",
		"--prefix", "vscode-v",
		"--prefix", "opencode-desktop-v",
		"vscode-v1.0.0", "opencode-desktop-v2.0.0", "other-v9.9.9",
	)
	if code != 0 || stdout != "other-v9.9.9\n" || stderr != "[INFO] 1 release(s) outside 2 current tag prefix(es)\n" {
		t.Errorf("cleanup = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "release-cleanup", "vscode-v1.0.0")
	if code != 1 || stdout != "" || stderr != "ERROR: release-cleanup needs at least one current tag prefix\n" {
		t.Errorf("cleanup no prefix = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestReleaseNotesCommand(t *testing.T) {
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "zed-1.33.0-x86_64.AppImage"), []byte("bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	const appImageSHA = "277089d91c0bdf4f2e6862ba7e4a07605119431f5d13f726dd352b06f1b206a9"
	header := "## Artifact checksums\n\nUpstream package integrity is verified against the declared artifact (release digest, signed release tarball or update manifest SHA-256) before packaging; the AppImage hashes are enforced by the `zed` cask at install.\n\n| Artifact | SHA-256 |\n| --- | --- |\n"
	code, stdout, stderr := runCommand(t, "release-notes", "--app", "zed", "--asset-dir", assets)
	want := header +
		"| Upstream package (amd64) | `n/a` |\n" +
		"| AppImage (x86_64) | `" + appImageSHA + "` |\n\n" +
		"### Sources\n- Upstream package (amd64): \n"
	if code != 0 || stderr != "" || stdout != want {
		t.Errorf("release-notes = (%d, %q, %q), want %q", code, stdout, stderr, want)
	}

	sha := strings.Repeat("a", 64)
	code, stdout, stderr = runCommand(t,
		"release-notes", "--app", "zed", "--asset-dir", assets,
		"--upstream", "amd64="+strings.Repeat("A", 64)+"=https://example.test/amd64",
	)
	wantWithUpstream := header +
		"| Upstream package (amd64) | `" + sha + "` |\n" +
		"| AppImage (x86_64) | `" + appImageSHA + "` |\n\n" +
		"### Sources\n- Upstream package (amd64): https://example.test/amd64\n"
	if code != 0 || stderr != "" || stdout != wantWithUpstream {
		t.Errorf("release-notes upstream = (%d, %q, %q)", code, stdout, stderr)
	}

	output := filepath.Join(t.TempDir(), "notes.md")
	code, stdout, stderr = runCommand(t, "release-notes", "--app", "zed", "--asset-dir", assets, "--output", output)
	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("release-notes output = (%d, %q, %q)", code, stdout, stderr)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Errorf("release-notes file = %q, want %q", data, want)
	}

	validation := []struct {
		name string
		args []string
		code int
		want string
	}{
		{
			name: "duplicate arch",
			args: []string{"release-notes", "--app", "zed", "--asset-dir", assets,
				"--upstream", "amd64=" + sha + "=https://example.test/a",
				"--upstream", "amd64=" + sha + "=https://example.test/b"},
			code: 2,
			want: "ERROR: --upstream given more than once for amd64\n",
		},
		{
			name: "bad arch",
			args: []string{"release-notes", "--app", "zed", "--asset-dir", assets,
				"--upstream", "riscv64=" + sha + "=https://example.test/a"},
			code: 2,
			want: "ERROR: --upstream arch must be amd64 or arm64, got \"riscv64\"\n",
		},
		{
			name: "short sha",
			args: []string{"release-notes", "--app", "zed", "--asset-dir", assets,
				"--upstream", "arm64=short=https://example.test/a"},
			code: 2,
			want: "ERROR: --upstream sha256 must be 64 hex characters, got \"short\"\n",
		},
		{
			name: "http url",
			args: []string{"release-notes", "--app", "zed", "--asset-dir", assets,
				"--upstream", "arm64=" + sha + "=http://example.test/a"},
			code: 2,
			want: "ERROR: --upstream url must be https: \"http://example.test/a\"\n",
		},
		{
			name: "malformed spec",
			args: []string{"release-notes", "--app", "zed", "--asset-dir", assets,
				"--upstream", "amd64=short"},
			code: 2,
			want: "ERROR: --upstream must be <arch>=<sha256>=<url>, got \"amd64=short\"\n",
		},
		{
			name: "empty output",
			args: []string{"release-notes", "--app", "zed", "--asset-dir", assets,
				"--output", ""},
			code: 2,
			want: "ERROR: --output must not be empty\n",
		},
	}
	for _, tc := range validation {
		code, stdout, stderr := runCommand(t, tc.args...)
		if code != tc.code || stdout != "" || stderr != tc.want {
			t.Errorf("%s = (%d, %q, %q), want %q", tc.name, code, stdout, stderr, tc.want)
		}
	}
	code, stdout, stderr = runCommand(t, "release-notes", "--app", "font-maple-mono-normal-nl-nf-mono", "--asset-dir", assets)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "is a font app") {
		t.Errorf("release-notes font = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "release-notes", "--app", "zed", "--asset-dir", filepath.Join(t.TempDir(), "absent"))
	if code != 1 || stdout != "" || !strings.Contains(stderr, "no such file or directory") {
		t.Errorf("release-notes missing assets = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestCaskReadAndCheck(t *testing.T) {
	code, stdout, stderr := runCommand(t, "cask", "--app", "zed")
	wantZed := `{"kind":"appimage","version":"1.33.0","sha256":{"amd64":"6f3e1e12b08d699db55dbfe81f6c583c9563faac3e3dd55bce59aab1591390fc"}}` + "\n"
	if code != 0 || stdout != wantZed || stderr != "" {
		t.Errorf("cask read zed = (%d, %q, %q)", code, stdout, stderr)
	}
	font := "font-maple-mono-normal-nl-nf-mono"
	code, stdout, stderr = runCommand(t, "cask", "--app", font)
	wantFont := `{"kind":"font","version":"8.0-beta.4","sha256":"ba5a2f8199127d55f34e368155aae3920821072122716a5b7090d73fc99a9853"}` + "\n"
	if code != 0 || stdout != wantFont || stderr != "" {
		t.Errorf("cask read font = (%d, %q, %q)", code, stdout, stderr)
	}

	code, stdout, stderr = runCommand(t, "cask", "--action", "check", "--app", "zed")
	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("cask check zed = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "cask", "--action", "check")
	if code != 0 || stdout != "" || stderr != "" {
		t.Errorf("cask check all = (%d, %q, %q)", code, stdout, stderr)
	}

	tap := t.TempDir()
	code, stdout, stderr = runCommand(t, "cask", "--action", "check", "--app", "zed", "--tap", tap)
	wantMissing := "[ERROR] missing cask " + filepath.Join(tap, "Casks", "zed.rb") + "\n"
	if code != 1 || stdout != "" || stderr != wantMissing {
		t.Errorf("cask check missing = (%d, %q, %q)", code, stdout, stderr)
	}

	if err := os.MkdirAll(filepath.Join(tap, "Casks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tap, "Casks", "zed.rb"), []byte("cask \"zed\" do\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCommand(t, "cask", "--action", "check", "--app", "zed", "--tap", tap)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "[ERROR] zed: expected one version stanza, found 0\n") {
		t.Errorf("cask check broken = (%d, %q, %q)", code, stdout, stderr)
	}

	code, stdout, stderr = runCommand(t, "cask", "--action", "bogus", "--app", "zed")
	if code != 2 || stdout != "" || stderr != "ERROR: Unknown cask action: bogus\n" {
		t.Errorf("cask bogus action = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "cask", "--action", "read", "--app", "zed", "--version", "1.0.0")
	if code != 2 || stdout != "" || stderr != "ERROR: option --version is not valid for cask read\n" {
		t.Errorf("cask read extra option = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "cask", "--action", "check", "--app", "zed", "--sha256", strings.Repeat("a", 64))
	if code != 2 || stdout != "" || stderr != "ERROR: option --sha256 is not valid for cask check\n" {
		t.Errorf("cask check extra option = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "cask")
	if code != 2 || stdout != "" || stderr != "ERROR: Missing required flag --app\n" {
		t.Errorf("cask missing app = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestCaskSetVersion(t *testing.T) {
	tap := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tap, "Casks"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := readFixture(t, "cask-example-before.rb")
	if err := os.WriteFile(filepath.Join(tap, "Casks", "zed.rb"), []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	code, stdout, stderr := runCommand(t,
		"cask", "--action", "set-version", "--tap", tap, "--app", "zed",
		"--version", "1.33.1", "--sha256-x86-64", hash,
	)
	wantFile := filepath.Join(tap, "Casks", "zed.rb")
	if code != 0 || stdout != wantFile+"\n" || stderr != "" {
		t.Fatalf("set-version = (%d, %q, %q)", code, stdout, stderr)
	}
	data, err := os.ReadFile(wantFile)
	if err != nil {
		t.Fatal(err)
	}
	if want := readFixture(t, "cask-example-after.rb"); string(data) != want {
		t.Errorf("updated cask differs from golden:\n%s", data)
	}

	font := "font-maple-mono-normal-nl-nf-mono"
	original, err := os.ReadFile(filepath.Join(repoRoot(t), "Casks", font+".rb"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tap, "Casks", font+".rb"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	fontHash := strings.Repeat("b", 64)
	code, stdout, stderr = runCommand(t,
		"cask", "--action", "set-version", "--tap", tap, "--app", font,
		"--version", "8.0-beta.5", "--sha256", fontHash,
	)
	wantFontFile := filepath.Join(tap, "Casks", font+".rb")
	if code != 0 || stdout != wantFontFile+"\n" || stderr != "" {
		t.Fatalf("font set-version = (%d, %q, %q)", code, stdout, stderr)
	}
	fontData, err := os.ReadFile(wantFontFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fontData), "  version \"8.0-beta.5\"\n") || !strings.Contains(string(fontData), "  sha256 \""+fontHash+"\"\n") {
		t.Errorf("updated font cask = %s", fontData)
	}

	validation := []struct {
		name string
		args []string
		code int
		want string
	}{
		{
			name: "sha256 on appimage",
			args: []string{"cask", "--action", "set-version", "--app", "zed", "--version", "1.0", "--sha256", hash},
			code: 2,
			want: "ERROR: --sha256 is unexpected for the per-architecture zed\n",
		},
		{
			name: "missing x86-64",
			args: []string{"cask", "--action", "set-version", "--app", "zed", "--version", "1.0"},
			code: 2,
			want: "ERROR: Missing required flag --sha256-x86-64\n",
		},
		{
			name: "empty x86-64",
			args: []string{"cask", "--action", "set-version", "--app", "zed", "--version", "1.0", "--sha256-x86-64", ""},
			code: 2,
			want: "ERROR: Missing required flag --sha256-x86-64\n",
		},
		{
			name: "arm64 on single-arch",
			args: []string{"cask", "--action", "set-version", "--app", "zed", "--version", "1.0", "--sha256-x86-64", hash, "--sha256-arm-64", hash},
			code: 2,
			want: "ERROR: --sha256-arm-64 is unexpected for single-arch (amd64) zed\n",
		},
		{
			name: "x86-64 on font",
			args: []string{"cask", "--action", "set-version", "--app", font, "--version", "1.0", "--sha256", hash, "--sha256-x86-64", hash},
			code: 2,
			want: "ERROR: --sha256-x86-64 is unexpected for the arch-independent " + font + "\n",
		},
		{
			name: "missing font sha",
			args: []string{"cask", "--action", "set-version", "--app", font, "--version", "1.0"},
			code: 2,
			want: "ERROR: Missing required flag --sha256\n",
		},
	}
	for _, tc := range validation {
		code, stdout, stderr := runCommand(t, tc.args...)
		if code != tc.code || stdout != "" || stderr != tc.want {
			t.Errorf("%s = (%d, %q, %q), want %q", tc.name, code, stdout, stderr, tc.want)
		}
	}
}

func TestClassifyFailure(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		code     string
		exitCode int
		evidence map[string]string
	}{
		{name: "descriptor", err: &descriptor.DescriptorError{Message: "bad"}, code: "DESCRIPTOR_INVALID", exitCode: 1},
		{name: "unavailable", err: &artifact.UpstreamUnavailableError{Message: "down", Evidence: map[string]string{"status": "503"}}, code: "UPSTREAM_UNAVAILABLE", exitCode: 3, evidence: map[string]string{"status": "503"}},
		{name: "conflict", err: &artifact.UpstreamConflictError{Message: "clash", Evidence: map[string]string{"field": "sha256"}}, code: "UPSTREAM_CONFLICT", exitCode: 7, evidence: map[string]string{"field": "sha256"}},
		{name: "guard", err: &guard.GuardViolationError{Message: "no"}, code: "GUARD_VIOLATION", exitCode: 4},
		{name: "checksum", err: &artifact.ChecksumMismatchError{Message: "mismatch"}, code: "CHECKSUM_MISMATCH", exitCode: 5},
		{name: "residual", err: &build.UpdaterResidualError{Message: "leftover"}, code: "UPDATER_RESIDUAL", exitCode: 6},
		{name: "wrapped", err: fmt.Errorf("outer: %w", &guard.GuardViolationError{Message: "no"}), code: "GUARD_VIOLATION", exitCode: 4},
	}
	for _, tc := range cases {
		verdict := ClassifyFailure(tc.err)
		if verdict == nil || string(verdict.Code) != tc.code || verdict.ExitCode != tc.exitCode {
			t.Errorf("%s verdict = %+v", tc.name, verdict)
			continue
		}
		if len(verdict.Evidence) != len(tc.evidence) {
			t.Errorf("%s evidence = %v, want %v", tc.name, verdict.Evidence, tc.evidence)
		}
		for key, value := range tc.evidence {
			if verdict.Evidence[key] != value {
				t.Errorf("%s evidence[%s] = %q, want %q", tc.name, key, verdict.Evidence[key], value)
			}
		}
	}
	if verdict := ClassifyFailure(fmt.Errorf("plain")); verdict != nil {
		t.Errorf("plain error verdict = %+v, want nil", verdict)
	}
}

func TestClassifiedFailureWritesFragment(t *testing.T) {
	tmp := t.TempDir()
	fragment := filepath.Join(tmp, "fragment.json")
	var stdout, stderr bytes.Buffer
	type boomOptions struct {
		FailureOut *string `cli:"failure-out"`
	}
	runner := cli.New([]cli.Command{cli.NewCommand[boomOptions](cli.Definition[boomOptions]{
		Name:    "boom",
		Summary: "return a classified failure",
		Run: func(_ *boomOptions, _ cli.Context) error {
			return &artifact.UpstreamUnavailableError{
				Message:  "registry timed out",
				Evidence: map[string]string{"status": "504"},
			}
		},
	})}, &stdout, &stderr)
	runner.SetFailurePolicy(NewFailurePolicy())
	code := runner.Run([]string{"boom", "--failure-out", fragment})
	if code != 3 || stdout.Len() != 0 || stderr.String() != "ERROR: registry timed out\n" {
		t.Fatalf("classified run = (%d, %q, %q)", code, stdout.String(), stderr.String())
	}
	data, err := os.ReadFile(fragment)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["code"] != "UPSTREAM_UNAVAILABLE" || parsed["message"] != "registry timed out" {
		t.Errorf("fragment = %v", parsed)
	}
	evidence, _ := parsed["evidence"].(map[string]any)
	if evidence["status"] != "504" {
		t.Errorf("fragment evidence = %v", parsed["evidence"])
	}
}
