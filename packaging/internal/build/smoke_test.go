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

func TestSmokeAppCannotDisguiseExitAsTimeout(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	for _, code := range []string{"124", "137"} {
		t.Run("exit "+code, func(t *testing.T) {
			app := smokeApp(t, t.TempDir(), "#!/bin/sh\nexit "+code+"\n")
			err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
			var smokeErr *SmokeFailedError
			if !errors.As(err, &smokeErr) || smokeErr.FailureMessage() != "smoke test: nonzero exit" {
				t.Errorf("error = %#v", err)
			}
		})
	}
}

func TestSmokeTimeoutPassesAndKillsUnresponsiveApp(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	options := SmokeOptions{TimeoutSeconds: 1, DefunctSeconds: 3}
	t.Run("graceful timeout", func(t *testing.T) {
		app := smokeApp(t, t.TempDir(), "#!/bin/sh\nsleep 30\n")
		if err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, options, io.Discard); err != nil {
			t.Fatalf("smoke error = %v", err)
		}
	})
	t.Run("ignores SIGTERM", func(t *testing.T) {
		app := smokeApp(t, t.TempDir(), "#!/bin/sh\ntrap '' TERM\nsleep 30\n")
		if err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, options, io.Discard); err != nil {
			t.Fatalf("smoke error = %v", err)
		}
	})
}

func TestSmokeScansOutputPastTruncationLimit(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nyes x | head -c 1200000\necho 'symbol lookup error: /lib/x.so.1: undefined symbol: late'\n")
	err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard)
	var smokeErr *SmokeFailedError
	if !errors.As(err, &smokeErr) || smokeErr.FailureMessage() != "smoke test: loader errors" || !strings.Contains(err.Error(), "truncated") {
		t.Errorf("error = %#v", err)
	}
}

func TestSmokeIsolatesDisplayEnvironment(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	t.Setenv("WAYLAND_SOCKET", "3")
	t.Setenv("WAYLAND_DISPLAY", "wayland-host")
	t.Setenv("DISPLAY", ":99")
	marker := filepath.Join(t.TempDir(), "env")
	app := smokeApp(t, t.TempDir(), "#!/bin/sh\nprintf '%s|%s|%s\n' \"${WAYLAND_SOCKET-unset}\" \"${WAYLAND_DISPLAY-unset}\" \"${DISPLAY-unset}\" > "+marker+"\n")
	if err := SmokeTestAppImage(context.Background(), app, nil, "wayland", nil, DefaultSmokeOptions(), io.Discard); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(strings.TrimSpace(string(got)), "|")
	if len(fields) != 3 || fields[0] != "unset" || fields[1] == "unset" || fields[1] == "wayland-host" || fields[2] != "unset" {
		t.Errorf("smoke env = %q, want WAYLAND_SOCKET/DISPLAY unset and a compositor WAYLAND_DISPLAY", got)
	}
	marker2 := filepath.Join(t.TempDir(), "env-xvfb")
	app2 := smokeApp(t, t.TempDir(), "#!/bin/sh\nprintf '%s|%s\n' \"${WAYLAND_SOCKET-unset}\" \"${WAYLAND_DISPLAY-unset}\" > "+marker2+"\n")
	if err := SmokeTestAppImage(context.Background(), app2, nil, "xvfb", nil, DefaultSmokeOptions(), io.Discard); err != nil {
		t.Fatal(err)
	}
	got2, err := os.ReadFile(marker2)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got2)) != "unset|unset" {
		t.Errorf("xvfb smoke env = %q, want Wayland variables unset", got2)
	}
}

func TestSmokeIsolatesHomeAndRuntime(t *testing.T) {
	withSmokePath(t, westonStubDir(t))
	markerDir := t.TempDir()
	workDir := t.TempDir()
	callerHome := filepath.Join(workDir, "caller-home")
	callerRuntime := filepath.Join(workDir, "caller-runtime")
	t.Setenv("TMPDIR", workDir)
	t.Setenv("HOME", callerHome)
	t.Setenv("XDG_RUNTIME_DIR", callerRuntime)
	t.Setenv("XAUTHORITY", filepath.Join(workDir, "caller-xauthority"))

	for _, display := range []string{"wayland", "xvfb"} {
		t.Run(display, func(t *testing.T) {
			marker := filepath.Join(markerDir, display)
			app := smokeApp(t, t.TempDir(), "#!/bin/sh\n"+
				"printf '%s|%s|%s|%s|%s|%s\\n' \"$HOME\" \"$XDG_RUNTIME_DIR\" \"${XAUTHORITY-unset}\" \"${WAYLAND_DISPLAY-unset}\" "+
				"\"$([ -O \"$HOME\" ] && echo owned || echo foreign)\" \"$([ -O \"$XDG_RUNTIME_DIR\" ] && echo owned || echo foreign)\" > "+marker+"\n")
			if err := SmokeTestAppImage(context.Background(), app, nil, display, nil, DefaultSmokeOptions(), io.Discard); err != nil {
				t.Fatalf("smoke error = %v", err)
			}
			data, err := os.ReadFile(marker)
			if err != nil {
				t.Fatal(err)
			}
			fields := strings.Split(strings.TrimSpace(string(data)), "|")
			if len(fields) != 6 {
				t.Fatalf("smoke env = %q", data)
			}
			home, runtime, xauthority, waylandDisplay, homeOwner, runtimeOwner := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5]
			if home == callerHome || home == callerRuntime || !strings.HasPrefix(home, workDir+string(os.PathSeparator)) {
				t.Errorf("HOME = %q, want a private directory under %q", home, workDir)
			}
			if runtime == callerHome || runtime == callerRuntime || !strings.HasPrefix(runtime, workDir+string(os.PathSeparator)) {
				t.Errorf("XDG_RUNTIME_DIR = %q, want a private directory under %q", runtime, workDir)
			}
			if xauthority != "unset" {
				t.Errorf("XAUTHORITY = %q, want it unset", xauthority)
			}
			if homeOwner != "owned" || runtimeOwner != "owned" {
				t.Errorf("HOME/XDG_RUNTIME_DIR ownership = %s/%s, want both owned by the smoke user", homeOwner, runtimeOwner)
			}
			if display == "wayland" {
				if waylandDisplay == "unset" || filepath.Dir(waylandDisplay) != runtime {
					t.Errorf("WAYLAND_DISPLAY = %q with XDG_RUNTIME_DIR = %q, want the socket inside the private runtime directory", waylandDisplay, runtime)
				}
			} else if waylandDisplay != "unset" || runtime != home {
				t.Errorf("xvfb env = WAYLAND_DISPLAY %q, XDG_RUNTIME_DIR %q, HOME %q", waylandDisplay, runtime, home)
			}
			if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("smoke home %q survived the run: %v", home, err)
			}
			if _, err := os.Stat(runtime); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("smoke runtime directory %q survived the run: %v", runtime, err)
			}
		})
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
