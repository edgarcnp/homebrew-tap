package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedWaylandHookMatchesRepoFile(t *testing.T) {
	repoHook, err := os.ReadFile(filepath.Join("..", "..", "lib", "shell", "wayland-only.hook"))
	if err != nil {
		t.Fatal(err)
	}
	if string(WaylandOnlyHook) != string(repoHook) {
		t.Error("embedded wayland-only.hook differs from packaging/lib/shell/wayland-only.hook")
	}
}

func TestFinalizeAppEmbeddedInstallsWaylandHook(t *testing.T) {
	appDir := t.TempDir()
	appsDir := t.TempDir()
	writeTestFile(t, appDir, "bin/app", []byte("binary"))
	app := workspaceDescriptor()
	app.WaylandOnly = true
	app.WaylandBackend = "gdk"
	if _, err := FinalizeAppEmbedded(app, appDir, appsDir); err != nil {
		t.Fatal(err)
	}
	hook, err := os.ReadFile(filepath.Join(appDir, "bin", WaylandHookName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hook), "This AppImage needs a Wayland session.") || !strings.Contains(string(hook), "export GDK_BACKEND=wayland") {
		t.Errorf("hook content = %q", hook)
	}
}
