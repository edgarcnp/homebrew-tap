package release_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/release"
)

func TestPlanReleasePrune(t *testing.T) {
	plan, err := release.PlanReleasePrune([]string{"vscode-v1.9.0", "vscode-v1.137.0", "vscode-v1.10.0"}, "vscode-v", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Versions, []string{"1.9.0", "1.10.0", "1.137.0"}) || !reflect.DeepEqual(plan.Stale, []string{"1.9.0"}) {
		t.Errorf("plan = %+v", plan)
	}
	plan, err = release.PlanReleasePrune([]string{"vscode-v1.0.109-1", "vscode-v1.0.109a", "vscode-v1.9.0"}, "vscode-v", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Stale, []string{"1.0.109-1", "1.0.109a"}) {
		t.Errorf("stale = %v", plan.Stale)
	}
	plan, err = release.PlanReleasePrune([]string{"other-v9.9.9", "vscode-v1.0.0", ""}, "vscode-v", 3)
	if err != nil || !reflect.DeepEqual(plan.Versions, []string{"1.0.0"}) || len(plan.Stale) != 0 {
		t.Errorf("plan = %+v, err = %v", plan, err)
	}
	if _, err := release.PlanReleasePrune([]string{"vscode-v"}, "vscode-v", 1); err == nil || !strings.Contains(err.Error(), "empty version") {
		t.Errorf("empty version error = %v", err)
	}
	if _, err := release.PlanReleasePrune([]string{"vscode-v../etc"}, "vscode-v", 1); err == nil || !strings.Contains(err.Error(), "Invalid package version") {
		t.Errorf("unparseable error = %v", err)
	}
	if _, err := release.PlanReleasePrune([]string{"vscode-v1.0.0"}, "vscode-v", -1); err == nil || !strings.Contains(err.Error(), "non-negative") {
		t.Errorf("negative keep error = %v", err)
	}
	if _, err := release.PlanReleasePrune([]string{"vscode-v1.0.0"}, "", 1); err == nil || !strings.Contains(err.Error(), "prefix must not be empty") {
		t.Errorf("empty prefix error = %v", err)
	}
}

func TestPlanReleaseCleanup(t *testing.T) {
	tags := []string{"vscode-v1.0.0", "opencode-rune-v0.0.0-dev-524", "opencode-desktop-v2.4.3", "other-v9.9.9", "vscode-v1.0.0"}
	got, err := release.PlanReleaseCleanup(tags, []string{"vscode-v", "opencode-desktop-v"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"opencode-rune-v0.0.0-dev-524", "other-v9.9.9"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cleanup = %v, want %v", got, want)
	}
	if _, err := release.PlanReleaseCleanup([]string{"vscode-v1.0.0"}, nil); err == nil || !strings.Contains(err.Error(), "at least one current tag prefix") {
		t.Errorf("empty prefixes error = %v", err)
	}
	if _, err := release.PlanReleaseCleanup([]string{"vscode-v1.0.0"}, []string{"vscode-v", ""}); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Errorf("empty prefix error = %v", err)
	}
	got, err = release.PlanReleaseCleanup([]string{"", "vscode-v1.0.0"}, []string{"vscode-v"})
	if err != nil || len(got) != 0 {
		t.Errorf("cleanup = %v, %v", got, err)
	}
}

func TestRenderReleaseNotes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "vscode-1.0.0-x86_64.AppImage"), []byte("amd64-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vscode-1.0.0-aarch64.AppImage"), []byte("arm64-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	notes, err := release.RenderReleaseNotes("vscode", "vscode", map[arch.Architecture]release.UpstreamRecord{
		arch.Amd64: {Sha256: strings.Repeat("a", 64), URL: "https://example.test/amd64"},
		arch.Arm64: {Sha256: strings.Repeat("b", 64), URL: "https://example.test/arm64"},
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	hash := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	tick := string(rune(96))
	for _, want := range []string{
		"| Artifact | SHA-256 |",
		"| Upstream package (amd64) | " + tick + strings.Repeat("a", 64) + tick + " |",
		"| Upstream package (arm64) | " + tick + strings.Repeat("b", 64) + tick + " |",
		"| AppImage (aarch64) | " + tick + hash("arm64-bytes") + tick + " |",
		"| AppImage (x86_64) | " + tick + hash("amd64-bytes") + tick + " |",
		"- Upstream package (amd64): https://example.test/amd64",
		"- Upstream package (arm64): https://example.test/arm64",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes missing %q:\n%s", want, notes)
		}
	}
	if !strings.HasSuffix(notes, "\n") {
		t.Error("notes must end with newline")
	}
	onlyAmd64 := t.TempDir()
	if err := os.WriteFile(filepath.Join(onlyAmd64, "vscode-1.0.0-x86_64.AppImage"), []byte("amd64-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	notes, err = release.RenderReleaseNotes("vscode", "vscode", nil, onlyAmd64)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notes, "| Upstream package (amd64) | "+tick+"n/a"+tick+" |") || strings.Contains(notes, "Upstream package (arm64)") {
		t.Errorf("single-arch notes wrong:\n%s", notes)
	}
}
