package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	return testutil.RepoRoot(t)
}

func runCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("TAPBUILD_REPO_ROOT", repoRoot(t))
	var stdout, stderr bytes.Buffer
	runner := cli.New(Table(&stdout, &stderr), &stdout, &stderr)
	runner.SetFailurePolicy(NewFailurePolicy())
	code := runner.Run(args)
	return code, stdout.String(), stderr.String()
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	return string(testutil.ContractFixture(t, name))
}

func TestTableListsPureCommandsInOrder(t *testing.T) {
	names := []string{}
	for _, command := range Table(&bytes.Buffer{}, &bytes.Buffer{}) {
		names = append(names, command.Name)
	}
	want := []string{
		"list-apps", "resolve-app", "descriptor", "descriptor-schema",
		"descriptor-env", "resolve", "metadata", "gate", "report",
		"retry-plan", "release-prune", "release-cleanup", "release-notes",
		"cask", "neutralize", "finalize", "render-desktop", "arch",
		"version-compare", "build", "ci", "check",
		"check-desktop-entries", "pin-builder-image", "verify-builder-image",
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("commands = %v, want %v", names, want)
	}
}

func TestListApps(t *testing.T) {
	code, stdout, stderr := runCommand(t, "list-apps")
	if code != 0 || stderr != "" {
		t.Fatalf("list-apps = (%d, %q, %q)", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "zed\n") || !strings.Contains(stdout, "font-maple-mono-normal-nl-nf-mono\n") {
		t.Fatalf("list-apps output = %q", stdout)
	}

	code, stdout, stderr = runCommand(t, "list-apps", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list-apps --json = (%d, %q, %q)", code, stdout, stderr)
	}
	var apps []string
	if err := json.Unmarshal([]byte(stdout), &apps); err != nil {
		t.Fatalf("list-apps --json output %q: %v", stdout, err)
	}
	if len(apps) == 0 {
		t.Fatal("list-apps --json returned no apps")
	}

	_, appImage, _ := runCommand(t, "list-apps", "--kind", "appimage")
	if !strings.Contains(appImage, "zed\n") || strings.Contains(appImage, "font-") {
		t.Errorf("--kind appimage output = %q", appImage)
	}
	_, fonts, _ := runCommand(t, "list-apps", "--kind", "font")
	if !strings.Contains(fonts, "font-maple-mono-normal-nl-nf-mono\n") || strings.Contains(fonts, "zed\n") {
		t.Errorf("--kind font output = %q", fonts)
	}

	code, stdout, stderr = runCommand(t, "list-apps", "--kind", "bogus")
	if code != 2 || stdout != "" || stderr != "ERROR: --kind must be appimage or font: bogus\n" {
		t.Errorf("--kind bogus = (%d, %q, %q)", code, stdout, stderr)
	}

	code, stdout, stderr = runCommand(t, "list-apps", "--bogus")
	if code != 2 || stdout != "" || stderr != "ERROR: unknown option --bogus\n" {
		t.Errorf("--bogus = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestRepoResolutionFromFlagAndEnv(t *testing.T) {
	root := repoRoot(t)
	t.Setenv("TAPBUILD_REPO_ROOT", "")
	code, stdout, stderr := runCommand(t, "list-apps", "--repo", root, "--kind", "font")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "font-maple-mono-normal-nl-nf-mono\n") {
		t.Errorf("--repo = (%d, %q, %q)", code, stdout, stderr)
	}

	t.Setenv("TAPBUILD_REPO_ROOT", root)
	code, stdout, stderr = runCommand(t, "descriptor", "--app", "zed", "--field", "id")
	if code != 0 || stderr != "" || stdout != "zed\n" {
		t.Errorf("TAPBUILD_REPO_ROOT = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestResolveApp(t *testing.T) {
	code, stdout, stderr := runCommand(t, "resolve-app", "--name", "zed")
	if code != 0 || stdout != "zed\n" || stderr != "" {
		t.Errorf("resolve zed = (%d, %q, %q)", code, stdout, stderr)
	}
	font := "font-maple-mono-normal-nl-nf-mono"
	code, stdout, stderr = runCommand(t, "resolve-app", "--name", font)
	if code != 0 || stdout != font+"\n" || stderr != "" {
		t.Errorf("resolve font = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "resolve-app", "--name", "nope")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "[ERROR] unknown app 'nope' (known: ") {
		t.Errorf("resolve unknown = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "resolve-app")
	if code != 2 || stdout != "" || stderr != "ERROR: Missing required flag --name\n" {
		t.Errorf("resolve missing name = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestDescriptorCommand(t *testing.T) {
	code, stdout, stderr := runCommand(t, "descriptor", "--app", "zed")
	if code != 0 || stderr != "" {
		t.Fatalf("descriptor zed = (%d, %q, %q)", code, stdout, stderr)
	}
	if want := readFixture(t, "descriptor-example.json"); stdout != want {
		t.Errorf("descriptor output differs from golden:\n%s", stdout)
	}

	code, stdout, stderr = runCommand(t, "descriptor", "--app", "zed", "--field", "id")
	if code != 0 || stdout != "zed\n" || stderr != "" {
		t.Errorf("field id = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "descriptor", "--app", "zed", "--field", "icon.source")
	if code != 0 || stdout != "zed.app/share/icons/hicolor/512x512/apps/zed.png\n" || stderr != "" {
		t.Errorf("field icon.source = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "descriptor", "--app", "zed", "--field", "binaryTargets.0")
	if code != 0 || stdout != "zed\n" || stderr != "" {
		t.Errorf("field binaryTargets.0 = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "descriptor", "--app", "zed", "--field", "artifact")
	wantArtifact := `{"kind":"github-release","repository":"https://api.github.com/repos/zed-industries/zed","assetNameTemplate":"zed-linux-{appimage_arch}.tar.gz","tagPrefix":"v","packageName":"zed"}` + "\n"
	if code != 0 || stdout != wantArtifact || stderr != "" {
		t.Errorf("field artifact = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "descriptor", "--app", "zed", "--field", "nope")
	if code != 2 || stdout != "" || stderr != "ERROR: Descriptor has no field nope\n" {
		t.Errorf("field nope = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestDescriptorFailureFragment(t *testing.T) {
	tmp := t.TempDir()
	fragment := filepath.Join(tmp, "fragment.json")
	code, stdout, stderr := runCommand(t, "descriptor", "--app", "no-such-app", "--failure-out", fragment)
	if code != 1 || stdout != "" {
		t.Fatalf("descriptor no-such-app = (%d, %q, %q)", code, stdout, stderr)
	}
	if want := readFixture(t, "failure-fragment.stderr.txt"); stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	data, err := os.ReadFile(fragment)
	if err != nil {
		t.Fatal(err)
	}
	if want := readFixture(t, "failure-fragment.json"); string(data) != want {
		t.Errorf("fragment = %s, want %s", data, want)
	}
}

func TestDescriptorSchemaGolden(t *testing.T) {
	code, stdout, stderr := runCommand(t, "descriptor-schema")
	if code != 0 || stderr != "" {
		t.Fatalf("descriptor-schema = (%d, %q, %q)", code, stdout, stderr)
	}
	if want := readFixture(t, "descriptor-schema.json"); stdout != want {
		t.Errorf("schema output differs from golden")
	}
}

func TestDescriptorEnvGolden(t *testing.T) {
	for format, fixture := range map[string]string{
		"env":    "descriptor-example.env",
		"output": "descriptor-example.output",
	} {
		args := []string{"descriptor-env", "--app", "zed"}
		if format == "output" {
			args = append(args, "--format", "output")
		}
		code, stdout, stderr := runCommand(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("descriptor-env %s = (%d, %q, %q)", format, code, stdout, stderr)
		}
		if want := readFixture(t, fixture); stdout != want {
			t.Errorf("descriptor-env %s output differs from golden:\n%s", format, stdout)
		}
	}
	code, stdout, stderr := runCommand(t, "descriptor-env", "--app", "zed", "--format", "bad")
	if code != 2 || stdout != "" || stderr != "ERROR: --format must be env or output\n" {
		t.Errorf("descriptor-env bad format = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "descriptor-env", "--app", "font-maple-mono-normal-nl-nf-mono")
	if code != 1 || stdout != "" || stderr != "ERROR: font-maple-mono-normal-nl-nf-mono is a font app: it has no AppImage build\n" {
		t.Errorf("descriptor-env font = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestMetadataCommand(t *testing.T) {
	tmp := t.TempDir()
	file := filepath.Join(tmp, "metadata.json")
	document := `{
  "package": "code",
  "version": "1.137.0",
  "architecture": "amd64",
  "repositoryPath": "pool/main/c/code/code_1.137.0_amd64.deb",
  "sha256": "` + strings.Repeat("a", 64) + `",
  "size": 1234,
  "repository": "https://packages.microsoft.com/repos/code",
  "path": null
}`
	if err := os.WriteFile(file, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"version":      "1.137.0\n",
		"url":          "https://packages.microsoft.com/repos/code/pool/main/c/code/code_1.137.0_amd64.deb\n",
		"path":         file + "\n",
		"sha256":       strings.Repeat("a", 64) + "\n",
		"size":         "1234\n",
		"architecture": "amd64\n",
	}
	for field, want := range cases {
		code, stdout, stderr := runCommand(t, "metadata", "--file", file, "--field", field)
		if code != 0 || stdout != want || stderr != "" {
			t.Errorf("metadata %s = (%d, %q, %q), want %q", field, code, stdout, stderr, want)
		}
	}
	code, stdout, stderr := runCommand(t, "metadata", "--file", file, "--field", "nope")
	if code != 1 || stdout != "" || stderr != "ERROR: Unknown metadata field: nope\n" {
		t.Errorf("metadata nope = (%d, %q, %q)", code, stdout, stderr)
	}
	missing := filepath.Join(tmp, "absent.json")
	code, stdout, stderr = runCommand(t, "metadata", "--file", missing, "--field", "version")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "no such file or directory") {
		t.Errorf("metadata missing = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestGateCommand(t *testing.T) {
	zedVersion := testutil.CaskVersion(t, "zed")
	zedRequested := zedVersion + ".1"
	opencodeVersion := testutil.CaskVersion(t, "opencode-desktop")
	opencodeRequested := "0.0.0"
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "not-ready",
			args: []string{"gate", "--app", "zed", "--requested-version", zedRequested},
			want: fmt.Sprintf("cask_version=%s\naction=skip\nreason=not-ready: no published artifact for %s\nnot_ready=true\nskipped=true\nrepair_cask=false\n", zedVersion, zedRequested),
		},
		{
			name: "repair-cask",
			args: []string{"gate", "--app", "zed", "--requested-version", zedRequested, "--artifact-version", zedRequested, "--release-exists"},
			want: fmt.Sprintf("cask_version=%s\naction=repair-cask\nreason=Release %s is already published; catching cask %s up\nnot_ready=false\nskipped=false\nrepair_cask=true\n", zedVersion, zedRequested, zedVersion),
		},
		{
			name: "ahead",
			args: []string{"gate", "--app", "opencode-desktop", "--requested-version", opencodeRequested, "--artifact-version", opencodeRequested, "--release-exists"},
			want: fmt.Sprintf("cask_version=%s\naction=skip\nreason=Cask %s is ahead of requested %s; skipping\nnot_ready=false\nskipped=true\nrepair_cask=false\n", opencodeVersion, opencodeVersion, opencodeRequested),
		},
		{
			name: "build",
			args: []string{"gate", "--app", "zed", "--requested-version", zedRequested, "--artifact-version", zedRequested},
			want: fmt.Sprintf("cask_version=%s\naction=build\nreason=Requested %s is newer than cask %s; building\nnot_ready=false\nskipped=false\nrepair_cask=false\n", zedVersion, zedRequested, zedVersion),
		},
		{
			name: "force",
			args: []string{"gate", "--app", "zed", "--requested-version", zedRequested, "--artifact-version", zedRequested, "--force"},
			want: fmt.Sprintf("cask_version=%s\naction=build\nreason=Forced smoke build of requested %s; release and cask pin ignored\nnot_ready=false\nskipped=false\nrepair_cask=false\n", zedVersion, zedRequested),
		},
	}
	for _, tc := range cases {
		code, stdout, stderr := runCommand(t, tc.args...)
		if code != 0 || stdout != tc.want || stderr != "" {
			t.Errorf("%s = (%d, %q, %q), want %q", tc.name, code, stdout, stderr, tc.want)
		}
	}
	code, stdout, stderr := runCommand(t, "gate", "--app", "font-maple-mono-normal-nl-nf-mono", "--requested-version", "8.0")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "is a font app") {
		t.Errorf("gate font = (%d, %q, %q)", code, stdout, stderr)
	}
	for _, args := range [][]string{
		{"gate", "--app", "zed", "--requested-version", "1.0\nnext_key=injected"},
		{"gate", "--app", "zed", "--requested-version", "1.0", "--artifact-version", "1.0\nnext_key=injected"},
	} {
		code, stdout, stderr = runCommand(t, args...)
		if code != 4 || stdout != "" || !strings.Contains(stderr, "must not contain newlines or NUL bytes") {
			t.Errorf("gate injection %v = (%d, %q, %q)", args, code, stdout, stderr)
		}
	}
}

func TestArchCommand(t *testing.T) {
	cases := map[string]string{
		"amd64":   "amd64 x86_64\n",
		"x86_64":  "amd64 x86_64\n",
		"arm64":   "arm64 aarch64\n",
		"aarch64": "arm64 aarch64\n",
	}
	for input, want := range cases {
		code, stdout, stderr := runCommand(t, "arch", "--arch", input)
		if code != 0 || stdout != want || stderr != "" {
			t.Errorf("arch %s = (%d, %q, %q)", input, code, stdout, stderr)
		}
	}
	code, stdout, stderr := runCommand(t, "arch", "--arch", "riscv64")
	if code != 1 || stdout != "" || stderr != "ERROR: Unsupported AppImage architecture: riscv64 (upstream packages support amd64 and arm64 only)\n" {
		t.Errorf("arch riscv64 = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestVersionCompareCommand(t *testing.T) {
	code, stdout, stderr := runCommand(t, "version-compare", "1.0.0", "1.0.1")
	if code != 0 || stdout != "-1\n" || stderr != "" {
		t.Errorf("compare -1 = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "1.0.0", "1.0.0")
	if code != 0 || stdout != "0\n" || stderr != "" {
		t.Errorf("compare 0 = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "1.0.1", "1.0.0")
	if code != 0 || stdout != "1\n" || stderr != "" {
		t.Errorf("compare 1 = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "--sort", "1.0.109a", "1.0.109-1", "1.0.109", "1.0.10")
	if code != 0 || stderr != "" || stdout != "1.0.10\n1.0.109\n1.0.109-1\n1.0.109a\n" {
		t.Errorf("sort = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "--sort")
	if code != 2 || stdout != "" || stderr != "ERROR: version-compare --sort needs at least one version\n" {
		t.Errorf("sort no args = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "1.0.0")
	if code != 2 || stdout != "" || stderr != "ERROR: version-compare needs two version arguments\n" {
		t.Errorf("one arg = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "1.0.0", "2.0.0", "0.1.0")
	if code != 2 || stdout != "" || stderr != "ERROR: version-compare needs two version arguments\n" {
		t.Errorf("three args = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "version-compare", "v1.0.0", "1.0.0")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "ERROR: ") {
		t.Errorf("invalid version = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestCICommands(t *testing.T) {
	code, stdout, stderr := runCommand(t, "ci", "plan-apps", "--requested", "zed")
	if code != 0 || stdout != "apps=[\"zed\"]\n" || stderr != "" {
		t.Errorf("plan-apps zed = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "ci", "plan-apps", "--requested", "all")
	if code != 0 || !strings.HasPrefix(stdout, "apps=[") || !strings.Contains(stderr, "building all apps:") {
		t.Errorf("plan-apps all = (%d, %q, %q)", code, stdout, stderr)
	}
	dir := t.TempDir()
	fragment := filepath.Join(dir, "report-code.json")
	code, stdout, stderr = runCommand(t, "ci", "plan-apps", "--requested", "no-such-app", "--failure-out", fragment)
	if code != 1 || stdout != "" {
		t.Errorf("plan-apps unknown = (%d, %q, %q)", code, stdout, stderr)
	}
	parsed := readFragment(t, fragment)
	if parsed["code"] != "UNKNOWN_APP" || !strings.Contains(parsed["message"].(string), "no app matches no-such-app") {
		t.Errorf("unknown fragment = %v", parsed)
	}
	fontFragment := filepath.Join(dir, "font.json")
	code, _, _ = runCommand(t, "ci", "plan-apps", "--requested", "font-maple-mono-normal-nl-nf-mono", "--failure-out", fontFragment)
	if code != 1 || readFragment(t, fontFragment)["code"] != "DESCRIPTOR_INVALID" {
		t.Errorf("plan-apps font = %d", code)
	}

	image := "ghcr.io/edgarcnp/tapbuild-base:2026.12.17.117@sha256:" + strings.Repeat("a", 64)
	matrixRepo := testutil.RepoWithBuilderPin(t, image)
	code, stdout, stderr = runCommand(t, "ci", "matrix", "--app", "zed", "--repo", matrixRepo)
	if code != 0 || !strings.Contains(stdout, "builder_image="+image+"\n") || !strings.Contains(stdout, "matrix={\"include\":[{\"architecture\":\"amd64\"") {
		t.Errorf("matrix = (%d, %q, %q)", code, stdout, stderr)
	}
	code, _, stderr = runCommand(t, "ci")
	if code != 2 || !strings.Contains(stderr, "ci needs an action") {
		t.Errorf("ci no action = (%d, %q)", code, stderr)
	}
	code, _, stderr = runCommand(t, "ci", "bogus")
	if code != 2 || !strings.Contains(stderr, "Unknown ci action: bogus") {
		t.Errorf("ci bogus = (%d, %q)", code, stderr)
	}
	code, _, stderr = runCommand(t, "ci", "matrix", "--app", "zed", "--tag", "zed-v1.0.0")
	if code != 2 || stderr != "ERROR: option --tag is not valid for ci matrix\n" {
		t.Errorf("ci matrix extra option = (%d, %q)", code, stderr)
	}
	code, _, stderr = runCommand(t, "ci", "detect", "--app", "zed", "--tag", "zed-v1.0.0")
	if code != 2 || stderr != "ERROR: option --tag is not valid for ci detect\n" {
		t.Errorf("ci detect extra option = (%d, %q)", code, stderr)
	}

	code, stdout, stderr = runCommand(t, "ci", "publish-rollback", "--tag", "zed-v1.0.0")
	if code != 0 || stdout != "none\n" || !strings.Contains(stderr, "did not create release") {
		t.Errorf("rollback none = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "ci", "publish-rollback", "--tag", "zed-v1.0.0", "--release-created", "--release-exists")
	if code != 0 || stdout != "delete-release\n" || !strings.Contains(stderr, "removing partial release") {
		t.Errorf("rollback delete = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestCIReportCommand(t *testing.T) {
	dir := t.TempDir()
	fragments := filepath.Join(dir, "report-codes")
	writeCommandFile(t, fragments, "report-code-zed-build-amd64/report-code.json", "{\"code\":\"BUILD_FAILED\",\"message\":\"boom\",\"stage\":\"build\"}\n")
	output := filepath.Join(dir, "run-report.json")
	public := filepath.Join(dir, "run-report-public.json")
	code, stdout, stderr := runCommand(t, "ci", "report",
		"--requested-app", "zed", "--app", "zed",
		"--run-id", "42", "--run-attempt", "1",
		"--build-result", "failure", "--publish-result", "skipped", "--pin-cask-result", "skipped",
		"--fragments-dir", fragments, "--download-outcome", "success",
		"--request-id", "req-1",
		"--output", output, "--public-output", public)
	if code != 0 || stdout != output+"\n" || !strings.Contains(stderr, "failure-code download outcome: success; files found: 1") {
		t.Fatalf("ci report = (%d, %q, %q)", code, stdout, stderr)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record["phase"] != "failed" || record["code"] != "BUILD_FAILED" || record["stage"] != "build" || record["message"] != "boom" || record["request_id"] != "req-1" {
		t.Errorf("record = %v", record)
	}
	publicData, err := os.ReadFile(public)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(publicData, &record); err != nil {
		t.Fatal(err)
	}
	if record["request_id"] != nil {
		t.Errorf("public record = %v", record)
	}
	code, _, stderr = runCommand(t, "ci", "report", "--requested-app", "zed", "--run-id", "0", "--run-attempt", "1", "--output", output)
	if code != 2 || !strings.Contains(stderr, "--run-id must be a positive run number") {
		t.Errorf("report bad run id = (%d, %q)", code, stderr)
	}
	code, _, stderr = runCommand(t, "ci", "report", "--requested-app", "zed", "--run-id", "42", "--run-attempt", "1", "--output", output, "--public-output", "")
	if code != 2 || stderr != "ERROR: --public-output must not be empty\n" {
		t.Errorf("report empty public output = (%d, %q)", code, stderr)
	}
	same := filepath.Join(dir, "same-report.json")
	code, _, stderr = runCommand(t, "ci", "report", "--requested-app", "zed", "--run-id", "42", "--run-attempt", "1", "--output", same, "--public-output", same)
	if code != 2 || stderr != "ERROR: --public-output must differ from --output\n" {
		t.Errorf("report same public output = (%d, %q)", code, stderr)
	}
	if _, err := os.Stat(same); !os.IsNotExist(err) {
		t.Errorf("same public output wrote %s: %v", same, err)
	}
}

func TestCheckCommand(t *testing.T) {
	code, stdout, stderr := runCommand(t, "check", "--all")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "checked zed\n") || !strings.Contains(stdout, "checked font-maple-mono-normal-nl-nf-mono\n") {
		t.Errorf("check --all = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "check")
	if code != 2 || stdout != "" || stderr != "ERROR: check needs --all\n" {
		t.Errorf("check = (%d, %q, %q)", code, stdout, stderr)
	}
}
