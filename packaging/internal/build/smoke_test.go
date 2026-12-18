package build

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func smokeScript(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func smokeApp(t *testing.T, dir, script string) string {
	t.Helper()
	return smokeScript(t, dir, "fake.AppImage", script)
}

func westonStubDir(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	weston := strings.Join([]string{
		"#!/bin/sh",
		"for arg do case \"$arg\" in --socket=*) socket=\"${arg#--socket=}\" ;; esac; done",
		"[ -n \"$socket\" ] || exit 1",
		"exec python3 -c 'import socket, sys, time",
		"s = socket.socket(socket.AF_UNIX); s.bind(sys.argv[1]); s.listen(8); time.sleep(600)' \\",
		"  \"${XDG_RUNTIME_DIR}/${socket}\"",
		"",
	}, "\n")
	smokeScript(t, dir, "weston", weston)
	xvfb := strings.Join([]string{
		"#!/bin/sh",
		"shift",
		"echo used > \"${XVFB_MARKER:-/dev/null}\"",
		"exec \"$@\"",
		"",
	}, "\n")
	smokeScript(t, dir, "xvfb-run", xvfb)
	return dir
}

func withSmokePath(t *testing.T, stubDir string) {
	t.Helper()
	t.Setenv("PATH", stubDir+":"+os.Getenv("PATH"))
}

func TestSmokeMissingAndNotExecutable(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.AppImage")
	err := SmokeTestAppImage(context.Background(), missing, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var missingErr *ArtifactMissingError
	if !errors.As(err, &missingErr) || missingErr.FailureMessage() != "smoke test: missing AppImage" {
		t.Errorf("missing error = %#v", err)
	}
	notExec := filepath.Join(dir, "plain.AppImage")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = SmokeTestAppImage(context.Background(), notExec, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var notExecErr *ArtifactMissingError
	if !errors.As(err, &notExecErr) || notExecErr.FailureMessage() != "smoke test: AppImage is not executable" {
		t.Errorf("not executable error = %#v", err)
	}
}

func TestSmokeWestonMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nsleep 0.1\n")
	err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var guard *guard.GuardViolationError
	if !errors.As(err, &guard) || guard.FailureMessage() != "smoke test: weston is missing" || !strings.Contains(err.Error(), "needs weston") {
		t.Errorf("weston missing error = %#v", err)
	}
}

func TestSmokeWestonExposesNoSocket(t *testing.T) {
	stubDir := t.TempDir()
	smokeScript(t, stubDir, "weston", "#!/bin/sh\nexit 1\n")
	withSmokePath(t, stubDir)
	t.Setenv("TMPDIR", t.TempDir())
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nsleep 0.1\n")
	err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var guard *guard.GuardViolationError
	if !errors.As(err, &guard) || guard.FailureMessage() != "smoke test: weston exposed no Wayland socket" || !strings.Contains(err.Error(), "did not expose a Wayland socket") {
		t.Errorf("weston socket error = %#v", err)
	}
}

func TestSmokeWaylandPassesAndCleansUp(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	workDir := t.TempDir()
	t.Setenv("TMPDIR", workDir)
	var stderr bytes.Buffer
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nsleep 0.2\n")
	if err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), &stderr); err != nil {
		t.Fatalf("smoke error = %v stderr=%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Smoke testing:") || !strings.Contains(stderr.String(), "Smoke test passed:") {
		t.Errorf("stderr = %q", stderr.String())
	}
	entries, _ := os.ReadDir(workDir)
	if len(entries) != 0 {
		t.Errorf("TMPDIR leftovers: %v", entries)
	}
}

func TestSmokeXvfbBranch(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	marker := filepath.Join(t.TempDir(), "xvfb-used")
	t.Setenv("XVFB_MARKER", marker)
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nsleep 0.2\n")
	if err := SmokeTestAppImage(context.Background(), app, nil, "xvfb", nil, DefaultSmokeOptions(), io.Discard); err != nil {
		t.Fatalf("smoke error = %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("xvfb marker: %v", err)
	}
}

func TestSmokeLoaderErrors(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\necho \"symbol lookup error: /lib/x.so.1: undefined symbol: foo\"\n")
	err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var smokeErr *SmokeFailedError
	if !errors.As(err, &smokeErr) || smokeErr.FailureMessage() != "smoke test: loader errors" || !strings.Contains(err.Error(), "loader errors") {
		t.Errorf("loader error = %#v", err)
	}
}

func TestSmokeUnreapedChildAndIgnore(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	withSmokePath(t, westonStubDir(t))
	options := SmokeOptions{TimeoutSeconds: 4, DefunctSeconds: 1}
	app := smokeApp(t, t.TempDir(), strings.Join([]string{
		"#!/bin/sh",
		"exec python3 -c 'import os, time",
		"if os.fork() == 0:",
		"    os.execvp(\"sh\", [\"sh\", \"-c\", \"exit 0\"])",
		"    os._exit(0)",
		"time.sleep(30)'",
		"",
	}, "\n"))
	err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, options, io.Discard)
	var smokeErr *SmokeFailedError
	if !errors.As(err, &smokeErr) || smokeErr.FailureMessage() != "smoke test: unreaped child" || !strings.Contains(err.Error(), "kept pid") {
		t.Errorf("unreaped error = %#v", err)
	}
	if err := SmokeTestAppImage(context.Background(), app, nil, "wayland", []string{"sh"}, options, io.Discard); err != nil {
		t.Errorf("ignored defunct error = %v", err)
	}
}

func TestSmokeNonzeroExitFails(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nexit 1\n")
	err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var smokeErr *SmokeFailedError
	if !errors.As(err, &smokeErr) || smokeErr.FailureMessage() != "smoke test: nonzero exit" || !strings.Contains(err.Error(), "exited with") {
		t.Errorf("nonzero exit error = %#v", err)
	}
}

func TestOptionsFromEnvSmokeFallback(t *testing.T) {
	options := OptionsFromEnv(func(key string) string {
		switch key {
		case "SMOKE_TIMEOUT":
			return "not-a-number"
		case "SMOKE_DEFUNCT_SECONDS":
			return "also-not"
		case "SQUASHFS_METADATA_SIDECAR":
			return ""
		}
		return ""
	})
	want := SmokeOptions{TimeoutSeconds: 20, DefunctSeconds: 3}
	if options.Smoke != want {
		t.Errorf("smoke options = %+v, want %+v", options.Smoke, want)
	}
	if options.metadataSidecar() != "1" {
		t.Errorf("sidecar default = %q", options.metadataSidecar())
	}
}
