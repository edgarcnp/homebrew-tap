package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testImageDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

var testBuilderImage = "ghcr.io/edgarcnp/fbr-builder-base:2026.10.01.7@" + testImageDigest

func withoutRefs(text string) []string {
	lines := strings.Split(text, "\n")
	out := []string{}
	for _, line := range lines {
		if !strings.Contains(line, "ghcr.io/edgarcnp/fbr-builder-base:") {
			out = append(out, line)
		}
	}
	return out
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func copyPinsFile(t *testing.T) string {
	t.Helper()
	source := filepath.Join(repoRoot(t), "packaging", "builder", "pins.json")
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "pins.json")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func runPin(t *testing.T, file, ref string, env ...string) result {
	t.Helper()
	base := os.Environ()
	if len(env) > 0 {
		base = withEnv(base, env...)
	}
	return runFBR(t, []string{"pin-builder-image", "--pins-file", file, "--image-ref", ref}, base)
}

func TestPinBuilderImageRewritesOnlyTheRef(t *testing.T) {
	file := copyPinsFile(t)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	res := runPin(t, file, testBuilderImage)
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(after, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["image"] != testBuilderImage {
		t.Errorf("image = %q", decoded["image"])
	}
	if !equalLines(withoutRefs(string(after)), withoutRefs(string(before))) {
		t.Error("pin script changed lines other than the image ref")
	}
}

func TestPinBuilderImageIsIdempotent(t *testing.T) {
	file := copyPinsFile(t)
	if res := runPin(t, file, testBuilderImage); res.status != 0 {
		t.Fatalf("first run: %s", res.stderr)
	}
	once, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if res := runPin(t, file, testBuilderImage); res.status != 0 {
		t.Fatalf("second run: %s", res.stderr)
	}
	twice, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(once) != string(twice) {
		t.Error("pin script is not idempotent")
	}
}

func TestPinBuilderImageLowercasesOwner(t *testing.T) {
	file := copyPinsFile(t)
	res := runPin(t, file, testBuilderImage, "GITHUB_REPOSITORY_OWNER=Edgarcnp")
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["image"] != testBuilderImage {
		t.Errorf("image = %q", decoded["image"])
	}
}

func TestPinBuilderImageRejectsMalformedRefBeforeWriting(t *testing.T) {
	file := copyPinsFile(t)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	res := runPin(t, file, "ghcr.io/edgarcnp/fbr-builder-base:latest")
	if res.status == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(res.stderr, "not a pinned fbr-builder-base reference") {
		t.Errorf("stderr = %q", res.stderr)
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("file changed after rejected ref")
	}
}

func TestPinBuilderImageFailsClosedWhenRefMissing(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pins.json")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := runPin(t, file, testBuilderImage)
	if res.status == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(res.stderr, "expected exactly one image reference") {
		t.Errorf("stderr = %q", res.stderr)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{}\n" {
		t.Errorf("file changed: %q", data)
	}
}

func TestBuilderImageRefLivesInPinsFileOnly(t *testing.T) {
	workflowPath := filepath.Join(repoRoot(t), ".github", "workflows", "build-appimage.yml")
	data, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	if !strings.Contains(workflow, "needs.detect.outputs.builder_image") {
		t.Error("build job should read its container image from the detect output")
	}
	if strings.Contains(workflow, "ghcr.io/edgarcnp/fbr-builder-base") {
		t.Error("image refs belong in packaging/builder/pins.json, not the workflow")
	}
}

const (
	verifyCommit  = "0123456789abcdef0123456789abcdef01234567"
	verifySource  = "https://github.com/edgarcnp/homebrew-tap"
	verifyName    = "ghcr.io/edgarcnp/fbr-builder-base"
	verifyVersion = "2026.12.07.108"
	verifyDigest  = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

var (
	verifyPinned = verifyName + ":" + verifyVersion + "@" + verifyDigest
	verifyShaRef = verifyName + ":sha-" + verifyCommit[:7]
)

const fakeDocker = `#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  pull) exit 0 ;;
  inspect)
    format="$3"
    case "${format}" in
      *RepoDigests*) printf '%s\n' "${FAKE_REPO_DIGEST:?}" ;;
      *revision*) printf '%s\n' "${FAKE_REVISION:?}" ;;
      *version*) printf '%s\n' "${FAKE_VERSION:?}" ;;
      *source*) printf '%s\n' "${FAKE_SOURCE:?}" ;;
      *) exit 2 ;;
    esac
    ;;
  *) exit 2 ;;
esac
`

func verifyFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "docker")
	writeExecutable(t, path, fakeDocker)
	return path
}

func runVerify(t *testing.T, docker, pinned, shaRef, commit, source string, extra ...string) result {
	t.Helper()
	env := withEnv(os.Environ(),
		"DOCKER="+docker,
		"FAKE_REVISION="+verifyCommit,
		"FAKE_VERSION="+verifyVersion,
		"FAKE_SOURCE="+verifySource,
		"FAKE_REPO_DIGEST="+verifyName+"@"+verifyDigest,
	)
	env = withEnv(env, extra...)
	args := []string{
		"verify-builder-image",
		"--pinned-ref", pinned,
		"--sha-ref", shaRef,
		"--commit", commit,
		"--source-url", source,
	}
	return runFBR(t, args, env)
}

func TestBuilderWorkflowUsesFBRCommands(t *testing.T) {
	workflow := readContractFile(t, repoRoot(t), ".github/workflows/builder.yml")
	for _, want := range []string{
		"uses: ./.github/actions/setup-packaging",
		"fbr verify-builder-image",
		"fbr pin-builder-image",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("builder.yml missing %q", want)
		}
	}
	for _, script := range []string{"verify-builder-image.sh", "pin-builder-image.sh"} {
		if strings.Contains(workflow, script) {
			t.Errorf("builder.yml still calls %s", script)
		}
	}
}

func TestVerifyBuilderImageAcceptsMatchingImage(t *testing.T) {
	docker := verifyFixture(t)
	res := runVerify(t, docker, verifyPinned, verifyShaRef, verifyCommit, verifySource)
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
	if !strings.Contains(res.stderr, "is "+verifyCommit+"'s image") {
		t.Errorf("stderr = %q", res.stderr)
	}
}

func TestVerifyBuilderImageRejectsMismatches(t *testing.T) {
	docker := verifyFixture(t)
	otherCommit := strings.Repeat("f", 40)
	otherDigest := "sha256:" + strings.Repeat("c", 64)
	cases := []struct {
		name   string
		pinned string
		shaRef string
		extra  []string
		want   string
	}{
		{
			name:   "other commit",
			pinned: verifyPinned,
			shaRef: verifyShaRef,
			extra:  []string{"FAKE_REVISION=" + otherCommit},
			want:   "was built from " + otherCommit + ", not 0123",
		},
		{
			name:   "other version",
			pinned: verifyPinned,
			shaRef: verifyShaRef,
			extra:  []string{"FAKE_VERSION=2026.11.30.7"},
			want:   "declares version 2026.11.30.7, and this tag is 2026.12.07.108",
		},
		{
			name:   "other source",
			pinned: verifyPinned,
			shaRef: verifyShaRef,
			extra:  []string{"FAKE_SOURCE=https://github.com/edgarcnp/other"},
			want:   "declares source https://github.com/edgarcnp/other",
		},
		{
			name:   "digest mismatch",
			pinned: verifyPinned,
			shaRef: verifyShaRef,
			extra:  []string{"FAKE_REPO_DIGEST=" + verifyName + "@" + otherDigest},
			want:   verifyShaRef + " resolves to " + verifyName + "@" + otherDigest + ", not " + verifyName + "@" + verifyDigest,
		},
		{
			name:   "sha tag from another image",
			pinned: verifyPinned,
			shaRef: "ghcr.io/edgarcnp/other:sha-0123456",
			want:   "sha tag does not belong to ghcr.io/edgarcnp/fbr-builder-base",
		},
		{
			name:   "not pinned",
			pinned: verifyName + ":latest",
			shaRef: verifyShaRef,
			want:   "not a pinned image reference",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := runVerify(t, docker, tc.pinned, tc.shaRef, verifyCommit, verifySource, tc.extra...)
			if res.status != 1 {
				t.Fatalf("status = %d, want 1", res.status)
			}
			if !strings.Contains(res.stderr, tc.want) {
				t.Errorf("stderr = %q, want substring %q", res.stderr, tc.want)
			}
		})
	}
}
