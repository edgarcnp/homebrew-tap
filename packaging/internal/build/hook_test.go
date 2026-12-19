package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestWaylandHookSkipsDisplayWhenSocketSet(t *testing.T) {
	dir := t.TempDir()
	hook := filepath.Join(dir, "wayland-only.hook")
	if err := os.WriteFile(hook, WaylandOnlyHook, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", `. "$1"`, "sh", hook)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"WAYLAND_SOCKET=3",
		"WAYLAND_DISPLAY=/nonexistent/wayland-0",
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WAYLAND_SOCKET with stale WAYLAND_DISPLAY rejected = (%v, %q)", err, output)
	}
}
