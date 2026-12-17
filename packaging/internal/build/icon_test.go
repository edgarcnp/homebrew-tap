package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func iconWorkspace(t *testing.T, d *descriptor.AppImageDescriptor, repoRoot, payloadRoot string) *Workspace {
	t.Helper()
	return &Workspace{
		RepoRoot:    repoRoot,
		Descriptor:  d,
		PackageName: d.Cask,
		AppDir:      filepath.Join(t.TempDir(), "appimage.AppDir"),
		PayloadRoot: payloadRoot,
		WorkDir:     t.TempDir(),
	}
}

func TestInstallIconFromPayload(t *testing.T) {
	repoRoot := t.TempDir()
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "usr/share/icons/app.png", []byte("png-bytes"))
	d := workspaceDescriptor()
	d.Icon = descriptor.IconConfig{Source: "usr/share/icons/app.png", Size: "128x128"}
	ws := iconWorkspace(t, d, repoRoot, payloadRoot)
	if err := os.MkdirAll(filepath.Join(ws.AppDir, "share/icons/hicolor/128x128/apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := InstallIcon(ws); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{"gitcomet.png", "share/icons/hicolor/128x128/apps/gitcomet.png"} {
		if data, err := os.ReadFile(filepath.Join(ws.AppDir, relative)); err != nil || string(data) != "png-bytes" {
			t.Errorf("%s = (%q, %v)", relative, data, err)
		}
	}
}

func TestInstallIconFromAppRepo(t *testing.T) {
	repoRoot := t.TempDir()
	payloadRoot := t.TempDir()
	writeTestFile(t, repoRoot, "packaging/apps/gitcomet/assets/icon.svg", []byte("svg-bytes"))
	d := workspaceDescriptor()
	d.Icon = descriptor.IconConfig{Source: "assets/icon.svg", Size: "scalable", Base: "app"}
	ws := iconWorkspace(t, d, repoRoot, payloadRoot)
	if err := os.MkdirAll(filepath.Join(ws.AppDir, "share/icons/hicolor/scalable/apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := InstallIcon(ws); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{"gitcomet.svg", "share/icons/hicolor/scalable/apps/gitcomet.svg"} {
		if data, err := os.ReadFile(filepath.Join(ws.AppDir, relative)); err != nil || string(data) != "svg-bytes" {
			t.Errorf("%s = (%q, %v)", relative, data, err)
		}
	}
}

func TestInstallIconTarballFallbackAndDotlessName(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "App-1.2.3/icon", []byte("icon-bytes"))
	d := workspaceDescriptor()
	d.Icon = descriptor.IconConfig{Source: "icon", Size: "256x256"}
	d.Payload = descriptor.Payload{Kind: "tarball-tree", TarballTree: &descriptor.TarballTreePayload{Kind: "tarball-tree"}}
	ws := iconWorkspace(t, d, t.TempDir(), payloadRoot)
	if err := os.MkdirAll(filepath.Join(ws.AppDir, "share/icons/hicolor/256x256/apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := InstallIcon(ws); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "gitcomet.png")); err != nil || string(data) != "icon-bytes" {
		t.Errorf("dotless icon = (%q, %v)", data, err)
	}
}

func TestInstallIconMissing(t *testing.T) {
	d := workspaceDescriptor()
	d.Icon = descriptor.IconConfig{Source: "missing.png", Size: "128x128"}
	ws := iconWorkspace(t, d, t.TempDir(), t.TempDir())
	err := InstallIcon(ws)
	if err == nil || !strings.Contains(err.Error(), "Missing upstream icon:") {
		t.Errorf("error = %v", err)
	}
}
