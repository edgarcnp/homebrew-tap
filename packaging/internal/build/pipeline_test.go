package build

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

type fakeResolver struct {
	calls   []artifact.ResolveRequest
	outcome artifact.ResolveOutcome
	err     error
}

func (f *fakeResolver) Resolve(ctx context.Context, art descriptor.Artifact, req artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
	f.calls = append(f.calls, req)
	return f.outcome, f.err
}

func readyOutcome(version string, path string) artifact.ResolveOutcome {
	metadata := metadata.Metadata{
		Package:        "gitcomet",
		Version:        version,
		Architecture:   arch.Amd64,
		RepositoryPath: "v" + version + "/payload",
		SHA256:         strings.Repeat("a", 64),
		Size:           4,
		Repository:     "https://example.invalid",
		Path:           &path,
	}
	return artifact.Ready(metadata)
}

func resolveWorkspace(t *testing.T) *Workspace {
	t.Helper()
	d := workspaceDescriptor()
	return &Workspace{
		RepoRoot:     "/repo",
		AppID:        d.ID,
		Descriptor:   d,
		Architecture: arch.Amd64,
		DebArch:      "amd64",
		WorkDir:      t.TempDir(),
		MetadataPath: "/work/metadata.json",
		Stdout:       io.Discard,
		Stderr:       &bytes.Buffer{},
	}
}

func TestResolvePayload(t *testing.T) {
	ws := resolveWorkspace(t)
	ws.Options.PackageVersion = "1.2.3"
	ws.Options.GitHubToken = "gh-token"
	ws.Options.GHToken = "fallback-token"
	payloadPath := "/work/payload.AppImage"
	resolver := &fakeResolver{outcome: readyOutcome("1.2.3", payloadPath)}
	if err := ResolvePayload(context.Background(), ws, resolver); err != nil {
		t.Fatal(err)
	}
	if len(resolver.calls) != 1 {
		t.Fatalf("calls = %d", len(resolver.calls))
	}
	req := resolver.calls[0]
	if req.Architecture != arch.Amd64 || req.RequestedVersion != "1.2.3" || req.OutputDir != ws.WorkDir ||
		req.MetadataPath != ws.MetadataPath || req.Token != "gh-token" || req.RepoRoot != "/repo" {
		t.Errorf("request = %+v", req)
	}
	if ws.PackageVersion != "1.2.3" || ws.PayloadPath != payloadPath {
		t.Errorf("resolved = %q %q", ws.PackageVersion, ws.PayloadPath)
	}
	if !strings.Contains(ws.Stderr.(*bytes.Buffer).String(), "[INFO] Resolved version 1.2.3") {
		t.Errorf("stderr = %q", ws.Stderr.(*bytes.Buffer).String())
	}

	ws2 := resolveWorkspace(t)
	ws2.Options.RequestedVersion = "2.0.0"
	ws2.Options.GHToken = "fallback-token"
	resolver2 := &fakeResolver{outcome: readyOutcome("2.0.0", payloadPath)}
	if err := ResolvePayload(context.Background(), ws2, resolver2); err != nil {
		t.Fatal(err)
	}
	if resolver2.calls[0].RequestedVersion != "2.0.0" || resolver2.calls[0].Token != "fallback-token" {
		t.Errorf("fallback request = %+v", resolver2.calls[0])
	}
}

func TestResolvePayloadErrors(t *testing.T) {
	ws := resolveWorkspace(t)
	if err := ResolvePayload(context.Background(), ws, &fakeResolver{}); err == nil || !strings.Contains(err.Error(), "PACKAGE_VERSION or REQUESTED_VERSION") {
		t.Errorf("missing version error = %v", err)
	}
	ws.Options.PackageVersion = "1.2.3"
	ws.Options.RequestedVersion = "1.2.4"
	if err := ResolvePayload(context.Background(), ws, &fakeResolver{}); err == nil || !strings.Contains(err.Error(), "!= REQUESTED_VERSION") {
		t.Errorf("conflict error = %v", err)
	}
	ws.Options.RequestedVersion = ""
	notReady := &fakeResolver{outcome: artifact.NotReady("release not found")}
	err := ResolvePayload(context.Background(), ws, notReady)
	var readyErr *artifact.NotReadyError
	if !errors.As(err, &readyErr) || readyErr.Message != "release not found" {
		t.Errorf("not ready error = %#v", err)
	}
	mismatch := &fakeResolver{outcome: readyOutcome("9.9.9", "/work/payload")}
	if err := ResolvePayload(context.Background(), ws, mismatch); err == nil || !strings.Contains(err.Error(), "Resolved version 9.9.9 != requested 1.2.3") {
		t.Errorf("mismatch error = %v", err)
	}
}

func TestBuildWorkspaceEndToEnd(t *testing.T) {
	base := t.TempDir()
	repoRoot := filepath.Join(base, "repo")
	stubDir := filepath.Join(base, "bin")
	workDir := filepath.Join(base, "work")
	distDir := filepath.Join(base, "dist")
	for _, dir := range []string{repoRoot, stubDir, workDir, distDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, repoRoot, "packaging/apps/gitcomet/templates/gitcomet.desktop", []byte(
		"[Desktop Entry]\nName=__PACKAGE_DISPLAY_NAME__\nComment=__PACKAGE_COMMENT__\nExec=gitcomet\nIcon=__PACKAGE_NAME__\nType=Application\nX-AppImage-Version=__VERSION__\n"))

	extractLog := filepath.Join(base, "extract.log")
	payloadPath := filepath.Join(base, "payload.AppImage")
	payloadScript := strings.Join([]string{
		"#!/bin/sh",
		"set -eu",
		"[ \"$1\" = \"--appimage-extract\" ]",
		"printf 'GH=%s GITHUB=%s\\n' \"${GH_TOKEN:-}\" \"${GITHUB_TOKEN:-}\" > \"$EXTRACT_LOG\"",
		"mkdir -p squashfs-root/usr/share/icons",
		"printf '#!/bin/sh\\nexit 0\\n' > squashfs-root/AppRun",
		"chmod 0755 squashfs-root/AppRun",
		"printf 'icon-bytes' > squashfs-root/usr/share/icons/icon.png",
		"",
	}, "\n")
	if err := os.WriteFile(payloadPath, []byte(payloadScript), 0o644); err != nil {
		t.Fatal(err)
	}
	qsLog := filepath.Join(base, "qs.log")
	aitLog := filepath.Join(base, "ait.log")
	qsScript := strings.Join([]string{
		"#!/bin/sh",
		"test -s \"$APPDIR/gitcomet.desktop\" || { echo 'No top level .desktop file found' >&2; exit 1; }",
		"printf 'args=%s HOOKS=%s GH=%s GITHUB=%s\\n' \"$*\" \"${ADD_HOOKS:-}\" \"${GH_TOKEN:-}\" \"${GITHUB_TOKEN:-}\" > \"$QS_LOG\"",
		"",
	}, "\n")
	writeStub(t, stubDir, "quick-sharun", qsScript)
	aitScript := strings.Join([]string{
		"#!/bin/sh",
		"set -eu",
		"printf 'OUTNAME=%s GH=%s GITHUB=%s\\n' \"$OUTNAME\" \"${GH_TOKEN:-}\" \"${GITHUB_TOKEN:-}\" > \"$AIT_LOG\"",
		"out=\"$OUTPATH/$OUTNAME\"",
		"cat > \"$out\" <<'EOF'",
		"#!/bin/sh",
		"if [ \"$1\" = \"--appimage-extract\" ]; then",
		"  mkdir -p squashfs-root",
		"  echo entry > squashfs-root/gitcomet.desktop",
		"  exit 0",
		"fi",
		"exit 0",
		"EOF",
		"",
	}, "\n")
	aitPath := writeStub(t, stubDir, "appimagetool", aitScript)
	xvfbMark := filepath.Join(base, "xvfb-used")
	writeStub(t, stubDir, "xvfb-run", strings.Join([]string{
		"#!/bin/sh",
		"shift",
		"echo used > \"$XVFB_MARKER\"",
		"exec \"$@\"",
		"",
	}, "\n"))

	t.Setenv("PATH", stubDir+":"+os.Getenv("PATH"))
	t.Setenv("EXTRACT_LOG", extractLog)
	t.Setenv("QS_LOG", qsLog)
	t.Setenv("AIT_LOG", aitLog)
	t.Setenv("XVFB_MARKER", xvfbMark)
	options := Options{
		TargetArch:      "amd64",
		PackageVersion:  "1.2.3",
		GitHubToken:     "secret-token",
		GHToken:         "other-token",
		WorkDirOverride: workDir,
		DistDirOverride: distDir,
		AppImageTool:    aitPath,
		Smoke:           SmokeOptions{TimeoutSeconds: 8, DefunctSeconds: 3},
	}

	d := workspaceDescriptor()
	d.Payload = &descriptor.AppImageTreePayload{Kind: "appimage-tree"}
	d.Icon = descriptor.IconConfig{Source: "usr/share/icons/icon.png", Size: "128x128"}
	d.WaylandOnly = false
	d.Updater = descriptor.UpdaterConfig{Env: packEnvMap(t, "{\"GITCOMET_NO_UPDATE_CHECK\":\"1\"}")}
	hooks := []string{"fix-namespaces.hook"}
	d.QuickSharun = descriptor.QuickSharunConfig{Hooks: &hooks}

	stderr := &bytes.Buffer{}
	stdout := &bytes.Buffer{}
	ws, err := InitWorkspace(repo.Repo{Root: repoRoot}, d, stdout, stderr, options)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &fakeResolver{outcome: readyOutcome("1.2.3", payloadPath)}
	if err := BuildWorkspace(context.Background(), repo.Repo{Root: repoRoot}, ws, resolver); err != nil {
		t.Fatalf("BuildWorkspace error = %v\nstderr=%s", err, stderr.String())
	}
	if len(resolver.calls) != 1 || resolver.calls[0].Token != "secret-token" || resolver.calls[0].RequestedVersion != "1.2.3" {
		t.Errorf("resolver calls = %+v", resolver.calls)
	}
	if data, err := os.ReadFile(extractLog); err != nil || string(data) != "GH= GITHUB=\n" {
		t.Errorf("extract env log = (%q, %v)", data, err)
	}
	if data, err := os.ReadFile(qsLog); err != nil || !strings.Contains(string(data), "HOOKS=fix-namespaces.hook GH= GITHUB=") {
		t.Errorf("quick-sharun log = (%q, %v)", data, err)
	}
	if data, err := os.ReadFile(aitLog); err != nil || string(data) != "OUTNAME=gitcomet-1.2.3-x86_64.AppImage GH= GITHUB=\n" {
		t.Errorf("appimagetool log = (%q, %v)", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, ".env")); err != nil || !strings.Contains(string(data), "GITCOMET_NO_UPDATE_CHECK=1") {
		t.Errorf(".env = (%q, %v)", data, err)
	}
	rootDesktop, err := os.ReadFile(filepath.Join(ws.AppDir, "gitcomet.desktop"))
	if err != nil || !strings.Contains(string(rootDesktop), "X-AppImage-Version=1.2.3") {
		t.Errorf("root desktop entry = (%q, %v)", rootDesktop, err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "share/applications/gitcomet.desktop")); err != nil || !strings.Contains(string(data), "X-AppImage-Version=1.2.3") {
		t.Errorf("desktop entry = (%q, %v)", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "gitcomet.png")); err != nil || string(data) != "icon-bytes" {
		t.Errorf("icon = (%q, %v)", data, err)
	}
	output := filepath.Join(distDir, "gitcomet-1.2.3-x86_64.AppImage")
	info, err := os.Stat(output)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("output = (%v, %v)", info, err)
	}
	if _, err := os.Stat(xvfbMark); err != nil {
		t.Errorf("smoke did not take xvfb branch: %v", err)
	}
	if !strings.Contains(stderr.String(), "[INFO] Built AppImage: "+output) {
		t.Errorf("stderr = %q", stderr.String())
	}
}
