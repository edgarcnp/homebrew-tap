package build

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

const (
	testEndpoint          = "update.code.visualstudio.com"
	testBinaryReplacement = "update.invalidupdate.invalid"
)

func descriptorWith(updater descriptor.UpdaterConfig) *descriptor.AppImageDescriptor {
	return &descriptor.AppImageDescriptor{
		Kind:            "appimage",
		ID:              "vscode",
		AppName:         "Visual Studio Code",
		DisplayName:     "Visual Studio Code",
		Comment:         "Code Editing. Redefined.",
		Cask:            "vscode",
		AssetPrefix:     "vscode",
		TagPrefix:       "vscode-v",
		SourceRepo:      "edgarcnp/homebrew-tap",
		SourceOwner:     "edgarcnp",
		SourceDir:       "packaging/apps/vscode",
		BuildCommand:    "./build.sh",
		DebloatArgs:     "--add-common",
		BuildPackages:   []string{},
		Architectures:   []string{"amd64", "arm64"},
		BinaryTargets:   []string{"code"},
		DesktopTemplate: "templates/vscode.desktop",
		Updater:         updater,
	}
}

func writeTestFile(t *testing.T, root, relative string, data []byte) {
	t.Helper()
	full := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, root, relative string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, relative))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func elfWith(endpoint string) []byte {
	return append([]byte{0x7f, 0x45, 0x4c, 0x46}, []byte("padding "+endpoint+" padding")...)
}

func allTargets() descriptor.PatchTargets { return descriptor.PatchTargets{All: true} }

func TestIsELF(t *testing.T) {
	if !IsELF(elfWith(testEndpoint)) {
		t.Error("IsELF rejected ELF magic")
	}
	if IsELF([]byte("\x00\x00" + testEndpoint)) {
		t.Error("IsELF accepted NUL-prefixed data")
	}
	if IsELF([]byte("plain text")) {
		t.Error("IsELF accepted plain text")
	}
	if IsELF([]byte{0x7f, 0x45}) {
		t.Error("IsELF accepted short magic")
	}
}

func TestNeutralizePatchesTextAndELF(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "bin/resources/app/out/main.js", []byte("const u = \""+testEndpoint+"\";"))
	writeTestFile(t, appDir, "bin/code-tunnel", elfWith(testEndpoint))
	elfBefore := readTestFile(t, appDir, "bin/code-tunnel")
	patch := &descriptor.EndpointPatch{
		From:              testEndpoint,
		TextReplacement:   "update.invalid",
		BinaryReplacement: testBinaryReplacement,
		Targets:           allTargets(),
	}
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		PatchEndpoint: patch,
		ResidualScan:  &descriptor.ResidualScan{Patterns: []string{testEndpoint}, Severity: "error"},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.PatchedFiles) != 2 {
		t.Fatalf("patched files = %v, want 2", report.PatchedFiles)
	}
	if got := string(readTestFile(t, appDir, "bin/resources/app/out/main.js")); got != "const u = \"update.invalid\";" {
		t.Errorf("text file = %q", got)
	}
	elfAfter := readTestFile(t, appDir, "bin/code-tunnel")
	if len(elfAfter) != len(elfBefore) {
		t.Errorf("ELF size changed: %d -> %d", len(elfBefore), len(elfAfter))
	}
	if strings.Contains(string(elfAfter), testEndpoint) {
		t.Error("ELF still contains endpoint")
	}
	if !strings.Contains(string(elfAfter), testBinaryReplacement) {
		t.Error("ELF missing binary replacement")
	}
	if len(report.Survivors) != 0 {
		t.Errorf("survivors = %v", report.Survivors)
	}
}

func TestNeutralizePatchesBinaryNonELFInPlace(t *testing.T) {
	appDir := t.TempDir()
	original := append([]byte{0x00, 0x01}, []byte(testEndpoint)...)
	original = append(original, 0x00, 0x02)
	writeTestFile(t, appDir, "bin/resources/app.asar", original)
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		PatchEndpoint: &descriptor.EndpointPatch{
			From:              testEndpoint,
			TextReplacement:   "update.invalid",
			BinaryReplacement: testBinaryReplacement,
			Targets:           allTargets(),
		},
		ResidualScan: &descriptor.ResidualScan{Patterns: []string{testEndpoint}, Severity: "error"},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.PatchedFiles) != 1 {
		t.Fatalf("patched files = %v, want 1", report.PatchedFiles)
	}
	after := readTestFile(t, appDir, "bin/resources/app.asar")
	if len(after) != len(original) {
		t.Errorf("binary size changed: %d -> %d", len(original), len(after))
	}
	if !strings.Contains(string(after), testBinaryReplacement) {
		t.Error("binary missing same-length replacement")
	}
}

func TestNeutralizePreservesPatchedFileMode(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "bin/little-genius", elfWith(testEndpoint))
	binary := filepath.Join(appDir, "bin/little-genius")
	if err := os.Chmod(binary, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		PatchEndpoint: &descriptor.EndpointPatch{
			From:              testEndpoint,
			TextReplacement:   "update.invalid",
			BinaryReplacement: testBinaryReplacement,
			Targets:           descriptor.PatchTargets{Paths: []string{"bin/little-genius"}},
		},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(binary)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("patched mode = %o, want 755", info.Mode().Perm())
	}
}

func TestNeutralizeSkipsNodeModulesButScansIt(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "node_modules/dep/index.js", []byte(testEndpoint))
	writeTestFile(t, appDir, "bin/readme.txt", []byte(testEndpoint))
	_, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		PatchEndpoint: &descriptor.EndpointPatch{
			From:              testEndpoint,
			TextReplacement:   "update.invalid",
			BinaryReplacement: testBinaryReplacement,
			Targets:           allTargets(),
		},
		ResidualScan: &descriptor.ResidualScan{Patterns: []string{testEndpoint}, Severity: "error"},
	}), appDir)
	var residual *UpdaterResidualError
	if !errors.As(err, &residual) || !strings.Contains(err.Error(), "neutralization incomplete") {
		t.Fatalf("error = %v, want UpdaterResidualError", err)
	}
	if got := string(readTestFile(t, appDir, "node_modules/dep/index.js")); got != testEndpoint {
		t.Errorf("vendored file was modified: %q", got)
	}
}

func TestNeutralizeWarningSeverity(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "bin/leftover", []byte(testEndpoint))
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		ResidualScan: &descriptor.ResidualScan{Patterns: []string{testEndpoint}, Severity: "warning"},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Warnings) != 1 || len(report.Survivors) != 1 {
		t.Errorf("report = %+v", report)
	}
}

func TestNeutralizeMissingJSONWarns(t *testing.T) {
	appDir := t.TempDir()
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		RemoveJSONKeys: &descriptor.JSONKeyRemoval{File: "resources/app/product.json", Keys: []string{"update"}},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Warnings) != 1 || !strings.Contains(strings.Join(report.Warnings, "\n"), "not found") {
		t.Errorf("warnings = %v", report.Warnings)
	}
}

func TestNeutralizeRejectsLengthChangingELF(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "bin/app", elfWith(testEndpoint))
	_, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		PatchEndpoint: &descriptor.EndpointPatch{
			From:              testEndpoint,
			TextReplacement:   "update.invalid",
			BinaryReplacement: "short",
			Targets:           descriptor.PatchTargets{Paths: []string{"bin/app"}},
		},
	}), appDir)
	if err == nil || !strings.Contains(err.Error(), "length mismatch") {
		t.Fatalf("error = %v, want length mismatch", err)
	}
}

func TestNeutralizeMissingExplicitTarget(t *testing.T) {
	appDir := t.TempDir()
	_, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		PatchEndpoint: &descriptor.EndpointPatch{
			From:              testEndpoint,
			TextReplacement:   "update.invalid",
			BinaryReplacement: testBinaryReplacement,
			Targets:           descriptor.PatchTargets{Paths: []string{"bin/absent"}},
		},
	}), appDir)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want missing target", err)
	}
}

func TestNeutralizeRemovesJSONKeysPreservingOrder(t *testing.T) {
	appDir := t.TempDir()
	original := "{\"nameShort\":\"Code\",\"updateUrl\":\"https://x\",\"nested\":{\"b\":1,\"a\":2},\"checksums\":{\"sha\":\"x\"}}\n"
	writeTestFile(t, appDir, "bin/resources/app/product.json", []byte(original))
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		RemoveJSONKeys: &descriptor.JSONKeyRemoval{
			File: "bin/resources/app/product.json",
			Keys: []string{"updateUrl", "checksums"},
		},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(report.RemovedJSONKeys, ","); got != "updateUrl,checksums" {
		t.Errorf("removed keys = %q", got)
	}
	want := "{\n\t\"nameShort\": \"Code\",\n\t\"nested\": {\n\t\t\"b\": 1,\n\t\t\"a\": 2\n\t}\n}\n"
	if got := string(readTestFile(t, appDir, "bin/resources/app/product.json")); got != want {
		t.Errorf("product.json = %q, want %q", got, want)
	}
	var parsed map[string]any
	if err := json.Unmarshal(readTestFile(t, appDir, "bin/resources/app/product.json"), &parsed); err != nil {
		t.Fatal(err)
	}
	if _, exists := parsed["updateUrl"]; exists {
		t.Error("updateUrl survived")
	}
	if _, exists := parsed["checksums"]; exists {
		t.Error("checksums survived")
	}
}

func TestNeutralizeRemovesOnlyPresentJSONKeysAndPreservesMode(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "bin/resources/app/product.json", []byte("{\"updateUrl\":\"https://x\",\"keep\":1}\n"))
	product := filepath.Join(appDir, "bin/resources/app/product.json")
	if err := os.Chmod(product, 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		RemoveJSONKeys: &descriptor.JSONKeyRemoval{
			File: "bin/resources/app/product.json",
			Keys: []string{"updateUrl", "checksums"},
		},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(report.RemovedJSONKeys, ","); got != "updateUrl" {
		t.Errorf("removed keys = %q, want only updateUrl", got)
	}
	info, err := os.Stat(product)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
}

func TestNeutralizeRequiredAndOptionalFeedRemoval(t *testing.T) {
	appDir := t.TempDir()
	writeTestFile(t, appDir, "bin/resources/app-update.yml", []byte("provider: generic\n"))
	required := &descriptor.FeedRemoval{Paths: []string{"bin/resources/app-update.yml"}, Required: true}
	report, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{RemoveFeed: required}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.RemovedFeedFiles) != 1 {
		t.Errorf("removed feeds = %v", report.RemovedFeedFiles)
	}
	_, err = NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{RemoveFeed: required}), appDir)
	var guard *guard.GuardViolationError
	if !errors.As(err, &guard) || !strings.Contains(err.Error(), "expected upstream update feed is missing") {
		t.Fatalf("second removal error = %v, want GuardViolationError", err)
	}
	optional, err := NeutralizeUpdater(descriptorWith(descriptor.UpdaterConfig{
		RemoveFeed: &descriptor.FeedRemoval{Paths: []string{"bin/resources/app-update.yml"}, Required: false},
	}), appDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(optional.RemovedFeedFiles) != 0 {
		t.Errorf("optional removed feeds = %v", optional.RemovedFeedFiles)
	}
}
