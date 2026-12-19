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
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

type packFixture struct {
	ws       *Workspace
	stubDir  string
	qsLog    string
	aitLog   string
	xvfbMark string
	output   string
	stderr   *bytes.Buffer
}

func packEnvMap(t *testing.T, text string) *descriptor.EnvMap {
	t.Helper()
	var env descriptor.EnvMap
	if err := env.UnmarshalJSON([]byte(text)); err != nil {
		t.Fatal(err)
	}
	return &env
}

func writeStub(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func newPackFixture(t *testing.T) *packFixture {
	t.Helper()
	base := t.TempDir()
	repoRoot := filepath.Join(base, "repo")
	workDir := filepath.Join(base, "work")
	distDir := filepath.Join(base, "dist")
	appDir := filepath.Join(distDir, "appimage.AppDir")
	stubDir := filepath.Join(base, "bin")
	for _, dir := range []string{repoRoot, workDir, distDir, stubDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeExecutable(t, appDir, "bin/app", "#!/bin/sh\nexit 0\n")
	if err := os.MkdirAll(filepath.Join(appDir, "share/icons/hicolor/128x128/apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	qsLog := filepath.Join(base, "qs.log")
	aitLog := filepath.Join(base, "ait.log")
	xvfbMark := filepath.Join(base, "xvfb-used")

	quickSharun := strings.Join([]string{
		"#!/bin/sh",
		"{",
		"  printf 'args=%s\\n' \"$*\"",
		"  printf 'APPDIR=%s\\n' \"$APPDIR\"",
		"  printf 'OUTPATH=%s\\n' \"$OUTPATH\"",
		"  printf 'OUTNAME=%s\\n' \"$OUTNAME\"",
		"  printf 'ARCH=%s\\n' \"$ARCH\"",
		"  printf 'VERSION=%s\\n' \"$VERSION\"",
		"  printf 'LD_LIBRARY_PATH=%s\\n' \"$LD_LIBRARY_PATH\"",
		"  printf 'ADD_HOOKS=%s\\n' \"$ADD_HOOKS\"",
		"  printf 'DEPLOY_OPENGL=%s\\n' \"$DEPLOY_OPENGL\"",
		"  printf 'GH_TOKEN=%s\\n' \"${GH_TOKEN:-}\"",
		"  printf 'GITHUB_TOKEN=%s\\n' \"${GITHUB_TOKEN:-}\"",
		"} > \"$QS_LOG\"",
		"",
	}, "\n")
	writeStub(t, stubDir, "quick-sharun", quickSharun)

	appImageTool := strings.Join([]string{
		"#!/bin/sh",
		"set -eu",
		"{",
		"  printf 'APPDIR=%s\\n' \"$APPDIR\"",
		"  printf 'OUTPATH=%s\\n' \"$OUTPATH\"",
		"  printf 'OUTNAME=%s\\n' \"$OUTNAME\"",
		"  printf 'SQUASHFS_METADATA_SIDECAR=%s\\n' \"${SQUASHFS_METADATA_SIDECAR:-}\"",
		"  printf 'GH_TOKEN=%s\\n' \"${GH_TOKEN:-}\"",
		"  printf 'GITHUB_TOKEN=%s\\n' \"${GITHUB_TOKEN:-}\"",
		"} > \"$AIT_LOG\"",
		"if [ \"${AIT_MODE:-create}\" = \"fail\" ]; then exit 1; fi",
		"if [ \"${AIT_MODE:-create}\" = \"missing\" ]; then exit 0; fi",
		"out=\"$OUTPATH/$OUTNAME\"",
		"cat > \"$out\" <<'EOF'",
		"#!/bin/sh",
		"if [ \"$1\" = \"--appimage-extract\" ]; then",
		"  mkdir -p squashfs-root",
		"  if [ \"${AIT_MODE:-create}\" = \"wrong-desktop\" ]; then",
		"    echo entry > squashfs-root/wrong.desktop",
		"  elif [ \"${AIT_MODE:-create}\" = \"loader-error\" ]; then",
		"    echo entry > squashfs-root/gitcomet.desktop",
		"  else",
		"    echo entry > squashfs-root/gitcomet.desktop",
		"  fi",
		"  exit 0",
		"fi",
		"if [ \"${AIT_MODE:-create}\" = \"loader-error\" ]; then",
		"  echo 'symbol lookup error: /lib/x.so.1: undefined symbol: foo'",
		"fi",
		"exit 0",
		"EOF",
		"chmod 0644 \"$out\"",
		"",
	}, "\n")
	// The mode is embedded in the generated script; the placeholder is replaced
	// with a shell variable reference resolved at run time.
	appImageTool = strings.ReplaceAll(appImageTool, "${AIT_MODE:-create}", "${AIT_MODE}")
	aitPath := writeStub(t, stubDir, "appimagetool", appImageTool)
	xvfb := strings.Join([]string{
		"#!/bin/sh",
		"shift",
		"echo used > \"$XVFB_MARKER\"",
		"exec \"$@\"",
		"",
	}, "\n")
	writeStub(t, stubDir, "xvfb-run", xvfb)

	t.Setenv("PATH", stubDir+":"+os.Getenv("PATH"))
	t.Setenv("AIT_MODE", "create")
	t.Setenv("QS_LOG", qsLog)
	t.Setenv("AIT_LOG", aitLog)
	t.Setenv("XVFB_MARKER", xvfbMark)
	t.Setenv("GH_TOKEN", "gh")
	t.Setenv("GITHUB_TOKEN", "github")

	d := workspaceDescriptor()
	d.Payload = &descriptor.DebFilesPayload{Kind: "deb-files", Files: []string{"usr/bin/app"}}
	d.Icon = descriptor.IconConfig{Source: "icon.png", Size: "128x128"}
	d.WaylandOnly = false
	d.Updater = descriptor.UpdaterConfig{Env: packEnvMap(t, "{\"GITCOMET_NO_UPDATE_CHECK\":\"1\"}")}
	hooks := []string{"fix-namespaces.hook"}
	d.QuickSharun = descriptor.QuickSharunConfig{Hooks: &hooks, Env: packEnvMap(t, "{\"DEPLOY_OPENGL\":\"1\"}")}
	stderr := &bytes.Buffer{}
	ws := &Workspace{
		RepoRoot:       repoRoot,
		AppID:          d.ID,
		Descriptor:     d,
		PackageName:    d.Cask,
		LauncherName:   d.Cask,
		Architecture:   arch.Amd64,
		DebArch:        "amd64",
		AppImageArch:   "x86_64",
		WorkDir:        workDir,
		DistDir:        distDir,
		AppDir:         appDir,
		PackageVersion: "1.2.3",
		Options: Options{
			AppImageTool:  aitPath,
			AddHooks:      "ambient.hook",
			LDLibraryPath: "/ambient",
			Smoke:         SmokeOptions{TimeoutSeconds: 8, DefunctSeconds: 3},
		},
		Stdout: io.Discard,
		Stderr: stderr,
	}
	ws.Runner = &Runner{Stdout: io.Discard, Stderr: stderr}
	return &packFixture{
		ws:       ws,
		stubDir:  stubDir,
		qsLog:    qsLog,
		aitLog:   aitLog,
		xvfbMark: xvfbMark,
		output:   filepath.Join(distDir, "gitcomet-1.2.3-x86_64.AppImage"),
		stderr:   stderr,
	}
}

func TestPackSuccess(t *testing.T) {
	f := newPackFixture(t)
	if err := RunPack(context.Background(), f.ws); err != nil {
		t.Fatalf("RunPack error = %v\nstderr=%s", err, f.stderr.String())
	}
	info, err := os.Stat(f.output)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o755 {
		t.Errorf("output = (%v, %v)", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(f.ws.AppDir, ".env")); err != nil || !strings.Contains(string(data), "GITCOMET_NO_UPDATE_CHECK=1") {
		t.Errorf(".env = (%q, %v)", data, err)
	}
	qs, _ := os.ReadFile(f.qsLog)
	wantLines := []string{
		"args=" + filepath.Join(f.ws.AppDir, "bin/app"),
		"APPDIR=" + f.ws.AppDir,
		"OUTPATH=" + f.ws.DistDir,
		"OUTNAME=gitcomet-1.2.3-x86_64.AppImage",
		"ARCH=x86_64",
		"VERSION=1.2.3",
		"LD_LIBRARY_PATH=" + filepath.Join(f.ws.AppDir, "bin") + ":/ambient",
		"ADD_HOOKS=ambient.hook:fix-namespaces.hook",
		"DEPLOY_OPENGL=1",
		"GH_TOKEN=",
		"GITHUB_TOKEN=",
	}
	for _, line := range wantLines {
		if !strings.Contains(string(qs), line+"\n") {
			t.Errorf("quick-sharun log missing %q:\n%s", line, qs)
		}
	}
	ait, _ := os.ReadFile(f.aitLog)
	for _, line := range []string{"OUTPATH=" + f.ws.DistDir, "OUTNAME=gitcomet-1.2.3-x86_64.AppImage", "SQUASHFS_METADATA_SIDECAR=1", "GH_TOKEN=", "GITHUB_TOKEN="} {
		if !strings.Contains(string(ait), line+"\n") {
			t.Errorf("appimagetool log missing %q:\n%s", line, ait)
		}
	}
	if _, err := os.Stat(f.xvfbMark); err != nil {
		t.Errorf("xvfb branch not used: %v", err)
	}
}

func TestPackHonorsSidecarOptOut(t *testing.T) {
	f := newPackFixture(t)
	f.ws.Options.SquashfsMetadataSidecar = "0"
	if err := RunPack(context.Background(), f.ws); err != nil {
		t.Fatalf("RunPack error = %v\nstderr=%s", err, f.stderr.String())
	}
	ait, _ := os.ReadFile(f.aitLog)
	if !strings.Contains(string(ait), "SQUASHFS_METADATA_SIDECAR=0\n") {
		t.Errorf("appimagetool log missing sidecar opt-out:\n%s", ait)
	}
}

func TestPackFailures(t *testing.T) {
	t.Run("missing appimagetool", func(t *testing.T) {
		f := newPackFixture(t)
		f.ws.Options.AppImageTool = ""
		err := RunPack(context.Background(), f.ws)
		if err == nil || !strings.Contains(err.Error(), "APPIMAGETOOL is not executable: <unset>") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("appimagetool fails", func(t *testing.T) {
		f := newPackFixture(t)
		t.Setenv("AIT_MODE", "fail")
		err := RunPack(context.Background(), f.ws)
		if err == nil || !strings.Contains(err.Error(), "appimagetool failed") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("missing output removes stale output", func(t *testing.T) {
		f := newPackFixture(t)
		if err := os.WriteFile(f.output, []byte("stale"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("AIT_MODE", "missing")
		err := RunPack(context.Background(), f.ws)
		var missing *ArtifactMissingError
		if !errors.As(err, &missing) || missing.FailureMessage() != "the build produced no AppImage at "+f.output {
			t.Errorf("error = %#v", err)
		}
		if _, statErr := os.Stat(f.output); !os.IsNotExist(statErr) {
			t.Errorf("stale output survived missing build: %v", statErr)
		}
	})
	t.Run("wrong desktop entry", func(t *testing.T) {
		f := newPackFixture(t)
		t.Setenv("AIT_MODE", "wrong-desktop")
		err := RunPack(context.Background(), f.ws)
		if err == nil || !strings.Contains(err.Error(), "ships 'wrong.desktop' at its root; expected only gitcomet.desktop") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("smoke loader error", func(t *testing.T) {
		f := newPackFixture(t)
		t.Setenv("AIT_MODE", "loader-error")
		err := RunPack(context.Background(), f.ws)
		var smokeErr *SmokeFailedError
		if !errors.As(err, &smokeErr) || smokeErr.FailureMessage() != "smoke test: loader errors" {
			t.Errorf("error = %#v", err)
		}
	})
	t.Run("missing quick-sharun", func(t *testing.T) {
		f := newPackFixture(t)
		t.Setenv("PATH", t.TempDir())
		err := RunPack(context.Background(), f.ws)
		if err == nil || !strings.Contains(err.Error(), "quick-sharun is required.") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestRunQuickSharunClassifiesMissingLibraries(t *testing.T) {
	base := t.TempDir()
	stubDir := filepath.Join(base, "bin")
	if err := os.MkdirAll(stubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := strings.Join([]string{
		"#!/bin/sh",
		"echo ' Starting deployment, checking if extra libraries need to be added...'",
		"echo ''",
		"echo '	libcrypto.so.3 => not found'",
		"echo '	libssl.so.3 => not found'",
		"echo ' /tmp/appimage.AppDir/bin/little-genius is missing libraries! Aborting...'",
		"exit 1",
		"",
	}, "\n")
	writeStub(t, stubDir, "quick-sharun", script)
	t.Setenv("PATH", stubDir+":"+os.Getenv("PATH"))
	ws := &Workspace{
		Descriptor: workspaceDescriptor(),
		WorkDir:    t.TempDir(),
		AppDir:     t.TempDir(),
		Stdout:     io.Discard,
		Stderr:     io.Discard,
	}
	ws.Runner = &Runner{Stdout: io.Discard, Stderr: io.Discard}
	err := RunQuickSharun(context.Background(), ws, []string{"target"}, nil)
	var missing *MissingPayloadLibError
	if !errors.As(err, &missing) || missing.FailureMessage() != "payload libraries missing from the build environment: libcrypto.so.3 libssl.so.3" {
		t.Errorf("error = %#v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "quick-sharun failed") {
		t.Errorf("message = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(ws.WorkDir, "quick-sharun.log")); statErr != nil {
		t.Errorf("log file missing: %v", statErr)
	}
}

func TestClassifyQuickSharunFailure(t *testing.T) {
	dir := t.TempDir()
	unrelated := filepath.Join(dir, "unrelated.log")
	if err := os.WriteFile(unrelated, []byte("Something unrelated went wrong\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := ClassifyQuickSharunFailure(unrelated); ok {
		t.Error("unrelated log was classified")
	}
	if _, ok := ClassifyQuickSharunFailure(filepath.Join(dir, "missing.log")); ok {
		t.Error("missing log was classified")
	}
}
