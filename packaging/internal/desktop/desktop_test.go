package desktop_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/desktop"
)

func writeEntry(t *testing.T, dir, name, execLine string) {
	t.Helper()
	body := "[Desktop Entry]\nType=Application\nName=" + name + "\nExec=" + execLine + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func vscode() *descriptor.AppImageDescriptor {
	return &descriptor.AppImageDescriptor{
		ID:            "vscode",
		Cask:          "vscode",
		AssetPrefix:   "vscode",
		BinaryTargets: []string{"code"},
	}
}

func TestCheckAcceptsExpectedCaskEntryAlone(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	result, err := desktop.Check(vscode(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Expected != "vscode.desktop" || !reflect.DeepEqual(result.Found, []string{"vscode.desktop"}) {
		t.Errorf("result = %+v", result)
	}
}

func TestCheckRejectsDuplicateArtifactEntry(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	writeEntry(t, dir, "vscode-alt.desktop", "env DESKTOPINTEGRATION=1 /home/edgarcnp/Applications/vscode-1.2.3-x86_64.AppImage %F")
	result, err := desktop.Check(vscode(), dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"vscode-alt.desktop", "vscode.desktop"}
	if !reflect.DeepEqual(result.Found, want) {
		t.Errorf("found = %v, want %v", result.Found, want)
	}
}

func TestCheckRejectsArtifactEntryAlone(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, "vscode-alt.desktop", "env DESKTOPINTEGRATION=1 /home/edgarcnp/Applications/vscode-1.2.3-x86_64.AppImage %F")
	result, err := desktop.Check(vscode(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Found, []string{"vscode-alt.desktop"}) || result.Expected != "vscode.desktop" {
		t.Errorf("result = %+v", result)
	}
}

func TestCheckIgnoresOtherApps(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	writeEntry(t, dir, "zed.desktop", "\"/home/linuxbrew/.linuxbrew/bin/zed\" %F")
	result, err := desktop.Check(vscode(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Found, []string{"vscode.desktop"}) {
		t.Errorf("found = %v", result.Found)
	}
}

func TestCheckIgnoresBinaryPrefixCollision(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	writeEntry(t, dir, "code-oss.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code-oss\" %F")
	result, err := desktop.Check(vscode(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Found, []string{"vscode.desktop"}) {
		t.Errorf("found = %v", result.Found)
	}
}

func TestCheckUsesCaskDesktopEntryBasename(t *testing.T) {
	app := vscode()
	app.CaskDesktopEntry = &descriptor.CaskDesktopEntry{From: "share/applications/dev.zed.Zed.desktop", Exec: "Exec=zed"}
	dir := t.TempDir()
	writeEntry(t, dir, "dev.zed.Zed.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	result, err := desktop.Check(app, dir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Expected != "dev.zed.Zed.desktop" || !reflect.DeepEqual(result.Found, []string{"dev.zed.Zed.desktop"}) {
		t.Errorf("result = %+v", result)
	}
}

func TestCheckUsesDesktopID(t *testing.T) {
	app := vscode()
	app.DesktopID = "vscode-ide"
	dir := t.TempDir()
	writeEntry(t, dir, "vscode-ide.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	result, err := desktop.Check(app, dir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Expected != "vscode-ide.desktop" || !reflect.DeepEqual(result.Found, []string{"vscode-ide.desktop"}) {
		t.Errorf("result = %+v", result)
	}
}

func TestCheckMissingApplicationsDir(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "missing")
	_, err := desktop.Check(vscode(), missingDir)
	var missing *desktop.MissingApplicationsDirError
	if !errors.As(err, &missing) {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(err.Error(), "no applications directory at "+missingDir) {
		t.Errorf("error = %v", err)
	}
}

func TestCheckHandlesCRLFAndIgnoresArgumentsMentioningAppImage(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	if err := os.WriteFile(filepath.Join(dir, "vscode.desktop"), []byte("[Desktop Entry]\r\nType=Application\r\nExec=\"/home/linuxbrew/.linuxbrew/bin/code\" %F\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := "[Desktop Entry]\nType=Application\nExec=/usr/bin/other /tmp/vscode-1.0-x86_64.AppImage\n"
	if err := os.WriteFile(filepath.Join(dir, "other.desktop"), []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := desktop.Check(vscode(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Found, []string{"vscode.desktop"}) {
		t.Errorf("found = %v, want only the CRLF cask entry", result.Found)
	}
}
