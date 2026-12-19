package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func packagedDesktopScript(t *testing.T, rootDir, argsFile string) string {
	t.Helper()
	scratch := t.TempDir()
	scriptPath := filepath.Join(scratch, "app.AppImage")
	script := "#!/bin/sh\n" +
		"set -eu\n" +
		"printf '%s\\n' \"$@\" > " + argsFile + "\n" +
		"[ \"$1\" = \"--appimage-extract\" ]\n" +
		"[ \"$2\" = \"*.desktop\" ]\n" +
		"mkdir -p squashfs-root\n" +
		"cp -a " + rootDir + "/*.desktop squashfs-root/ 2>/dev/null || true\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(scriptPath, 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

func TestAssertPackagedDesktopAcceptsLauncherEntry(t *testing.T) {
	scratch := t.TempDir()
	rootDir := filepath.Join(scratch, "root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, rootDir, "app.desktop", []byte("[Desktop Entry]\nName=App\n"))
	argsFile := filepath.Join(scratch, "args")
	appImage := packagedDesktopScript(t, rootDir, argsFile)
	t.Setenv("TMPDIR", scratch)
	if err := AssertPackagedDesktop(context.Background(), &Runner{Stdout: io.Discard, Stderr: io.Discard}, appImage, "app"); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(argsFile)
	if string(args) != "--appimage-extract\n*.desktop\n" {
		t.Errorf("args = %q", args)
	}
	entries, _ := os.ReadDir(scratch)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "tapbuild-desktop.") {
			t.Errorf("scratch directory left behind: %s", entry.Name())
		}
	}
}

func TestAssertPackagedDesktopRejectsWrongOrMissingEntries(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  string
	}{
		{"wrong token", []string{"app-token.desktop"}, "ships 'app-token.desktop' at its root; expected only app.desktop"},
		{"second entry", []string{"app.desktop", "app-token.desktop"}, "ships 'app-token.desktop\napp.desktop' at its root"},
		{"none", nil, "ships 'no desktop entry' at its root"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			rootDir := filepath.Join(scratch, "root")
			if err := os.MkdirAll(rootDir, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, file := range tc.files {
				writeTestFile(t, rootDir, file, []byte("[Desktop Entry]\nName=App\n"))
			}
			argsFile := filepath.Join(scratch, "args")
			appImage := packagedDesktopScript(t, rootDir, argsFile)
			t.Setenv("TMPDIR", scratch)
			err := AssertPackagedDesktop(context.Background(), &Runner{Stdout: io.Discard, Stderr: io.Discard}, appImage, "app")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
			entries, _ := os.ReadDir(scratch)
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "tapbuild-desktop.") {
					t.Errorf("scratch directory left behind on failure: %s", entry.Name())
				}
			}
		})
	}
}

func TestAssertPackagedDesktopExtractFailure(t *testing.T) {
	script := filepath.Join(t.TempDir(), "broken.AppImage")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := AssertPackagedDesktop(context.Background(), &Runner{Stdout: io.Discard, Stderr: io.Discard}, script, "app")
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("Desktop entry check: --appimage-extract failed for %s", script)) {
		t.Errorf("error = %v", err)
	}
}

func TestAssertPackagedDesktopRejectsNonRegularEntries(t *testing.T) {
	for _, tc := range []struct {
		name       string
		extraLink  string
		linkTarget string
		want       string
	}{
		{"extra symlink", "other.desktop", "app.desktop", "ships 'app.desktop\nother.desktop' at its root"},
		{"expected symlink", "", "target.txt", "ships app.desktop as a non-regular file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			rootDir := filepath.Join(scratch, "root")
			if err := os.MkdirAll(rootDir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, rootDir, "app.desktop", []byte("[Desktop Entry]\nName=App\n"))
			argsFile := filepath.Join(scratch, "args")
			appImage := packagedDesktopScript(t, rootDir, argsFile)
			t.Setenv("TMPDIR", scratch)
			if tc.extraLink != "" {
				if err := os.Symlink(tc.linkTarget, filepath.Join(rootDir, tc.extraLink)); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Remove(filepath.Join(rootDir, "app.desktop")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(tc.linkTarget, filepath.Join(rootDir, "app.desktop")); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, rootDir, tc.linkTarget, []byte("[Desktop Entry]\nName=App\n"))
			}
			err := AssertPackagedDesktop(context.Background(), &Runner{Stdout: io.Discard, Stderr: io.Discard}, appImage, "app")
			var guardErr *guard.GuardViolationError
			if !errors.As(err, &guardErr) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want guard violation containing %q", err, tc.want)
			}
		})
	}
}
