package build

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func fakeTool(t *testing.T, dir, name, body string) string {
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

func extractWorkspace(t *testing.T, d *descriptor.AppImageDescriptor, payloadPath string) *Workspace {
	t.Helper()
	workDir := t.TempDir()
	appDir := t.TempDir()
	return &Workspace{
		Descriptor:   d,
		WorkDir:      workDir,
		AppDir:       appDir,
		PayloadPath:  payloadPath,
		DebArch:      "amd64",
		AppImageArch: "x86_64",
		Runner:       &Runner{Stdout: io.Discard, Stderr: io.Discard},
	}
}

func TestExtractAppImageTree(t *testing.T) {
	workDir := t.TempDir()
	payload := filepath.Join(workDir, "payload.AppImage")
	script := "#!/bin/sh\nset -eu\n[ \"$1\" = \"--appimage-extract\" ]\nmkdir -p squashfs-root/bin\necho binary > squashfs-root/bin/app\n"
	if err := os.WriteFile(payload, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "appimage-tree", AppImageTree: &descriptor.AppImageTreePayload{Kind: "appimage-tree"}}
	ws := extractWorkspace(t, d, payload)
	ws.WorkDir = workDir
	if err := ExtractPayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(workDir, "extracted", "squashfs-root")
	if ws.PayloadRoot != want {
		t.Errorf("PayloadRoot = %q, want %q", ws.PayloadRoot, want)
	}
	if data, err := os.ReadFile(filepath.Join(want, "bin", "app")); err != nil || string(data) != "binary\n" {
		t.Errorf("extracted app = (%q, %v)", data, err)
	}
	if info, err := os.Stat(payload); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("payload was not made executable: %v %v", info, err)
	}
}

func TestExtractAppImageTreeClearsReusedDirectory(t *testing.T) {
	workDir := t.TempDir()
	stale := filepath.Join(workDir, "extracted", "squashfs-root", "stale")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(workDir, "payload.AppImage")
	script := "#!/bin/sh\nset -eu\nmkdir -p squashfs-root/bin\necho binary > squashfs-root/bin/app\n"
	if err := os.WriteFile(payload, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "appimage-tree", AppImageTree: &descriptor.AppImageTreePayload{Kind: "appimage-tree"}}
	ws := extractWorkspace(t, d, payload)
	ws.WorkDir = workDir
	if err := ExtractPayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale extracted file survived: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(workDir, "extracted", "squashfs-root", "bin", "app")); err != nil || string(data) != "binary\n" {
		t.Errorf("fresh extracted app = (%q, %v)", data, err)
	}
}

func TestExtractAppImageMissingRoot(t *testing.T) {
	workDir := t.TempDir()
	payload := filepath.Join(workDir, "payload.AppImage")
	if err := os.WriteFile(payload, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "appimage-tree", AppImageTree: &descriptor.AppImageTreePayload{Kind: "appimage-tree"}}
	ws := extractWorkspace(t, d, payload)
	ws.WorkDir = workDir
	err := ExtractPayload(context.Background(), ws)
	if err == nil || !strings.Contains(err.Error(), "upstream AppImage extracted to no squashfs-root") {
		t.Errorf("error = %v", err)
	}
}

func TestExtractDebPayload(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "dpkg.log")
	body := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"$DPKG_LOG\"\n" +
		"if [ \"$1\" = \"-f\" ]; then echo \"$DPKG_ARCH\"; exit 0; fi\n" +
		"if [ \"$1\" = \"-x\" ]; then mkdir -p \"$3/usr/bin\"; echo app > \"$3/usr/bin/app\"; exit 0; fi\n" +
		"exit 1\n"
	fakeTool(t, binDir, "dpkg-deb", body)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	t.Setenv("DPKG_LOG", logPath)
	t.Setenv("DPKG_ARCH", "amd64")
	payload := filepath.Join(t.TempDir(), "payload.deb")
	if err := os.WriteFile(payload, []byte("deb"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "deb-tree", DebTree: &descriptor.DebTreePayload{Kind: "deb-tree", Tree: "usr/bin"}}
	ws := extractWorkspace(t, d, payload)
	ws.WorkDir = t.TempDir()
	if err := ExtractPayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if ws.PayloadRoot != filepath.Join(ws.WorkDir, "deb-payload") {
		t.Errorf("PayloadRoot = %q", ws.PayloadRoot)
	}
	if data, err := os.ReadFile(filepath.Join(ws.PayloadRoot, "usr/bin/app")); err != nil || string(data) != "app\n" {
		t.Errorf("extracted = (%q, %v)", data, err)
	}
	logged, _ := os.ReadFile(logPath)
	if !strings.Contains(string(logged), "-f "+payload+" Architecture") || !strings.Contains(string(logged), "-x "+payload+" ") {
		t.Errorf("dpkg log = %q", logged)
	}
}

func TestExtractDebArchMismatch(t *testing.T) {
	binDir := t.TempDir()
	fakeTool(t, binDir, "dpkg-deb", "#!/bin/sh\nif [ \"$1\" = \"-f\" ]; then echo arm64; exit 0; fi\nexit 1\n")
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	payload := filepath.Join(t.TempDir(), "payload.deb")
	if err := os.WriteFile(payload, []byte("deb"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "deb-tree", DebTree: &descriptor.DebTreePayload{Kind: "deb-tree", Tree: "usr/bin"}}
	ws := extractWorkspace(t, d, payload)
	err := ExtractPayload(context.Background(), ws)
	if err == nil || !strings.Contains(err.Error(), "Package arch arm64 != requested amd64") {
		t.Errorf("error = %v", err)
	}
}

func TestExtractTarballTree(t *testing.T) {
	payload := filepath.Join(t.TempDir(), "payload.tar.gz")
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	content := []byte("binary")
	if err := tw.WriteHeader(&tar.Header{Name: "app/bin/tool", Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "tarball-tree", TarballTree: &descriptor.TarballTreePayload{Kind: "tarball-tree"}}
	ws := extractWorkspace(t, d, payload)
	ws.WorkDir = t.TempDir()
	if err := ExtractPayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if ws.PayloadRoot != filepath.Join(ws.WorkDir, "tar-payload") {
		t.Errorf("PayloadRoot = %q", ws.PayloadRoot)
	}
	if data, err := os.ReadFile(filepath.Join(ws.PayloadRoot, "app/bin/tool")); err != nil || string(data) != "binary" {
		t.Errorf("extracted = (%q, %v)", data, err)
	}
}

func TestExtractUnknownKind(t *testing.T) {
	d := workspaceDescriptor()
	d.Payload = descriptor.Payload{Kind: "unknown"}
	ws := extractWorkspace(t, d, "/tmp/x")
	err := ExtractPayload(context.Background(), ws)
	if err == nil || !strings.Contains(err.Error(), "Unknown payload kind in descriptor: unknown") {
		t.Errorf("error = %v", err)
	}
}
