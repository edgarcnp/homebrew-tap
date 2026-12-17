package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fontApp = "font-maple-mono-normal-nl-nf-mono"

func writeCommandFile(t *testing.T, root, relative, content string) {
	t.Helper()
	full := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFragment(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestResolveValidation(t *testing.T) {
	dir := t.TempDir()
	metadata := filepath.Join(dir, "metadata.json")
	outputDir := filepath.Join(dir, "out")

	code, stdout, stderr := runCommand(t, "resolve", "--app", fontApp, "--arch", "amd64",
		"--requested-version", "8.0-beta.4", "--output-dir", outputDir, "--metadata", metadata)
	if code != 2 || stdout != "" || !strings.Contains(stderr, "--arch is unexpected for the arch-independent") {
		t.Errorf("font arch = (%d, %q, %q)", code, stdout, stderr)
	}

	code, _, stderr = runCommand(t, "resolve", "--app", "vscode",
		"--requested-version", "1.0.0", "--output-dir", outputDir, "--metadata", metadata)
	if code != 2 || !strings.Contains(stderr, "Missing required flag --arch") {
		t.Errorf("missing arch = (%d, %q)", code, stderr)
	}

	code, _, stderr = runCommand(t, "resolve", "--app", "vscode", "--arch", "riscv64",
		"--requested-version", "1.0.0", "--output-dir", outputDir, "--metadata", metadata)
	if code != 2 || !strings.Contains(stderr, "--arch must be one of amd64, arm64") {
		t.Errorf("bad arch = (%d, %q)", code, stderr)
	}

	code, _, stderr = runCommand(t, "resolve", "--app", "vscode", "--arch", "amd64",
		"--output-dir", outputDir, "--metadata", metadata)
	if code != 2 || !strings.Contains(stderr, "--requested-version") {
		t.Errorf("missing version = (%d, %q)", code, stderr)
	}
}

func TestResolveFailurePathsBeforeNetwork(t *testing.T) {
	dir := t.TempDir()
	outputDir := filepath.Join(dir, "out")
	metadata := filepath.Join(outputDir, "metadata.json")
	fragment := filepath.Join(dir, "fragment.json")

	code, stdout, stderr := runCommand(t, "resolve", "--app", "vscode", "--arch", "amd64",
		"--requested-version", "1.0.0", "--output-dir", outputDir,
		"--metadata", filepath.Join(dir, "outside.json"), "--failure-out", fragment)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "metadataPath must be inside") {
		t.Errorf("metadata containment = (%d, %q, %q)", code, stdout, stderr)
	}
	if _, err := os.Stat(fragment); !os.IsNotExist(err) {
		t.Errorf("unclassified failure wrote a fragment")
	}

	code, _, stderr = runCommand(t, "resolve", "--app", "zed", "--arch", "amd64",
		"--requested-version", "bad version", "--output-dir", outputDir,
		"--metadata", metadata, "--failure-out", fragment)
	if code != 1 || !strings.Contains(stderr, "Invalid requested version: bad version") {
		t.Errorf("invalid version = (%d, %q)", code, stderr)
	}
	if _, err := os.Stat(fragment); !os.IsNotExist(err) {
		t.Errorf("invalid version wrote a fragment")
	}

	code, _, stderr = runCommand(t, "resolve", "--app", "nope", "--arch", "amd64",
		"--requested-version", "1.0.0", "--output-dir", outputDir,
		"--metadata", metadata, "--failure-out", fragment)
	if code != 1 || !strings.Contains(stderr, "Unknown app") {
		t.Errorf("unknown app = (%d, %q)", code, stderr)
	}
	parsed := readFragment(t, fragment)
	if parsed["code"] != "DESCRIPTOR_INVALID" || !strings.Contains(parsed["message"].(string), "Unknown app") {
		t.Errorf("fragment = %v", parsed)
	}
}

func TestNeutralizeCommandClassifications(t *testing.T) {
	dir := t.TempDir()
	fragment := filepath.Join(dir, "feed-fragment.json")
	code, stdout, stderr := runCommand(t, "neutralize", "--app", "wfhelper", "--appdir", dir, "--failure-out", fragment)
	if code != 4 || stdout != "" || !strings.Contains(stderr, "expected upstream update feed is missing") {
		t.Fatalf("missing feed = (%d, %q, %q)", code, stdout, stderr)
	}
	parsed := readFragment(t, fragment)
	if parsed["code"] != "GUARD_VIOLATION" || !strings.Contains(parsed["message"].(string), "expected upstream update feed is missing") {
		t.Errorf("guard fragment = %v", parsed)
	}
	if strings.Contains(parsed["message"].(string), "\n") {
		t.Errorf("guard message contains a newline")
	}

	survivorDir := t.TempDir()
	writeCommandFile(t, survivorDir, "node_modules/pkg/index.js", "const url = \"update.code.visualstudio.com\";\n")
	residualFragment := filepath.Join(survivorDir, "residual-fragment.json")
	code, stdout, stderr = runCommand(t, "neutralize", "--app", "vscode", "--appdir", survivorDir, "--failure-out", residualFragment)
	if code != 6 || stdout != "" || !strings.Contains(stderr, "neutralization incomplete") {
		t.Fatalf("survivor = (%d, %q, %q)", code, stdout, stderr)
	}
	parsed = readFragment(t, residualFragment)
	if parsed["code"] != "UPDATER_RESIDUAL" || !strings.Contains(parsed["message"].(string), "neutralization incomplete") {
		t.Errorf("residual fragment = %v", parsed)
	}
	if strings.Contains(parsed["message"].(string), "\n") {
		t.Errorf("residual message contains a newline")
	}

	never := filepath.Join(survivorDir, "never.json")
	code, stdout, stderr = runCommand(t, "neutralize", "--app", "vscode",
		"--appdir", filepath.Join(survivorDir, "absent"), "--failure-out", never)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "ERROR:") {
		t.Errorf("absent appdir = (%d, %q, %q)", code, stdout, stderr)
	}
	if _, err := os.Stat(never); !os.IsNotExist(err) {
		t.Errorf("unclassified neutralize failure wrote a fragment")
	}

	code, _, stderr = runCommand(t, "neutralize", "--app", "vscode")
	if code != 2 || !strings.Contains(stderr, "--appdir") {
		t.Errorf("missing appdir = (%d, %q)", code, stderr)
	}
}

func TestNeutralizeCommandSuccess(t *testing.T) {
	dir := t.TempDir()
	writeCommandFile(t, dir, "bin/resources/app/out/main.js", "const u = \"update.code.visualstudio.com\";\n")
	writeCommandFile(t, dir, "bin/resources/app/product.json", "{\"nameShort\":\"Code\",\"updateUrl\":\"https://x\",\"checksums\":{\"a\":1}}\n")
	code, stdout, stderr := runCommand(t, "neutralize", "--app", "vscode", "--appdir", dir)
	if code != 0 || stdout != "" {
		t.Fatalf("neutralize = (%d, %q, %q)", code, stdout, stderr)
	}
	for _, want := range []string{
		"[INFO] patched " + filepath.Join(dir, "bin/resources/app/out/main.js"),
		"[INFO] removed updateUrl, checksums",
		"[INFO] verified no residual updater endpoints in " + dir,
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
	mainJS, err := os.ReadFile(filepath.Join(dir, "bin/resources/app/out/main.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mainJS), "update.invalid") {
		t.Errorf("main.js = %q", mainJS)
	}
	product, err := os.ReadFile(filepath.Join(dir, "bin/resources/app/product.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(product), "updateUrl") || strings.Contains(string(product), "checksums") {
		t.Errorf("product.json = %q", product)
	}

	feedDir := t.TempDir()
	writeCommandFile(t, feedDir, "bin/resources/app-update.yml", "provider: generic\n")
	code, _, stderr = runCommand(t, "neutralize", "--app", "wfhelper", "--appdir", feedDir)
	if code != 0 || !strings.Contains(stderr, "[INFO] removed update feed "+filepath.Join(feedDir, "bin/resources/app-update.yml")) {
		t.Errorf("wfhelper neutralize = (%d, %q)", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(feedDir, "bin/resources/app-update.yml")); !os.IsNotExist(err) {
		t.Errorf("update feed survived")
	}
}

func TestFinalizeCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCommand(t, "finalize", "--app", "zed", "--appdir", dir)
	if code != 0 || stdout != "" {
		t.Fatalf("finalize zed = (%d, %q, %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "[INFO] wrote ZED_UPDATE_EXPLANATION to "+filepath.Join(dir, ".env")) {
		t.Errorf("zed stderr = %q", stderr)
	}
	envData, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if string(envData) != "ZED_UPDATE_EXPLANATION=Installed by Homebrew: run brew upgrade --cask zed\n" {
		t.Errorf("zed .env = %q", envData)
	}
	hookData, err := os.ReadFile(filepath.Join(dir, "bin", "00-wayland-only.hook"))
	if err != nil {
		t.Fatal(err)
	}
	repoHook, err := os.ReadFile(filepath.Join(repoRoot(t), "packaging", "internal", "build", "assets", "wayland-only.hook"))
	if err != nil {
		t.Fatal(err)
	}
	if string(hookData) != string(repoHook) {
		t.Errorf("zed wayland hook differs from source")
	}

	firefoxDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(firefoxDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCommand(t, "finalize", "--app", "firefox", "--appdir", firefoxDir)
	if code != 0 || stdout != "" {
		t.Fatalf("finalize firefox = (%d, %q, %q)", code, stdout, stderr)
	}
	envData, err = os.ReadFile(filepath.Join(firefoxDir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	wantEnv := "MOZ_LEGACY_PROFILES=1\nMOZ_APP_LAUNCHER=${APPIMAGE}\nSHARUN_FALLBACK_LIBRARY_PATH=/usr/lib/x86_64-linux-gnu:/usr/lib/wsl/lib\n"
	if string(envData) != wantEnv {
		t.Errorf("firefox .env = %q, want %q", envData, wantEnv)
	}
	for _, installed := range []string{"bin/rdd-sandbox-nvidia.hook", "bin/defaults/pref/vaapi-defaults.js", "bin/00-wayland-only.hook"} {
		if _, err := os.Stat(filepath.Join(firefoxDir, installed)); err != nil {
			t.Errorf("firefox missing %s: %v", installed, err)
		}
	}

	code, _, stderr = runCommand(t, "finalize", "--app", "zed")
	if code != 2 || !strings.Contains(stderr, "--appdir") {
		t.Errorf("missing appdir = (%d, %q)", code, stderr)
	}
	code, _, stderr = runCommand(t, "finalize", "--app", fontApp, "--appdir", dir)
	if code != 1 || !strings.Contains(stderr, "is a font app: it has no AppImage build") {
		t.Errorf("font finalize = (%d, %q)", code, stderr)
	}
}

func TestRenderDesktopCommand(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runCommand(t, "render-desktop", "--app", "gitcomet", "--version", "1.2.3", "--appdir", dir)
	destination := filepath.Join(dir, "gitcomet.desktop")
	if code != 0 || stdout != destination+"\n" || stderr != "" {
		t.Fatalf("render-desktop = (%d, %q, %q)", code, stdout, stderr)
	}
	data, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\nX-AppImage-Version=1.2.3\n") {
		t.Errorf("desktop entry = %q", data)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("desktop entry mode = %o, want 644", info.Mode().Perm())
	}

	code, _, stderr = runCommand(t, "render-desktop", "--app", "gitcomet", "--version", "1.0.0;rm -rf /", "--appdir", dir)
	if code != 1 || !strings.Contains(stderr, "Unsafe desktop entry version") {
		t.Errorf("unsafe version = (%d, %q)", code, stderr)
	}
	code, _, stderr = runCommand(t, "render-desktop", "--app", fontApp, "--version", "1.0.0", "--appdir", dir)
	if code != 1 || !strings.Contains(stderr, "is a font app: it has no AppImage build") {
		t.Errorf("font render-desktop = (%d, %q)", code, stderr)
	}
}
