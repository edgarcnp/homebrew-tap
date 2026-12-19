package build

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func elfBytes(machine uint16) []byte {
	header := make([]byte, 20)
	copy(header, []byte{0x7f, 'E', 'L', 'F'})
	header[4] = 2
	header[5] = 1
	binary.LittleEndian.PutUint16(header[18:20], machine)
	return header
}

func stageWorkspace(t *testing.T, d *descriptor.AppImageDescriptor, payloadRoot string) *Workspace {
	t.Helper()
	return &Workspace{
		Descriptor:   d,
		WorkDir:      t.TempDir(),
		DistDir:      t.TempDir(),
		AppDir:       filepath.Join(t.TempDir(), "appimage.AppDir"),
		PayloadRoot:  payloadRoot,
		DebArch:      "amd64",
		AppImageArch: "x86_64",
		Runner:       &Runner{Stdout: os.Stdout, Stderr: os.Stderr},
	}
}

func TestPayloadTarballRoot(t *testing.T) {
	payloadRoot := t.TempDir()
	d := workspaceDescriptor()
	d.Payload = &descriptor.TarballTreePayload{Kind: "tarball-tree"}
	if err := os.MkdirAll(filepath.Join(payloadRoot, "App-1.2.3"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := PayloadTarballRoot(d, payloadRoot)
	if err != nil || root != "App-1.2.3" {
		t.Errorf("root = (%q, %v)", root, err)
	}
	writeTestFile(t, payloadRoot, "second/file", []byte("x"))
	if _, err := PayloadTarballRoot(d, payloadRoot); err == nil || !strings.Contains(err.Error(), "exactly one top-level directory") {
		t.Errorf("two entries error = %v", err)
	}
	d.Payload.(*descriptor.TarballTreePayload).Root = "declared"
	if root, err := PayloadTarballRoot(d, payloadRoot); err != nil || root != "declared" {
		t.Errorf("explicit root = (%q, %v)", root, err)
	}
}

func TestIsExcludedPayloadEntry(t *testing.T) {
	d := workspaceDescriptor()
	exclude := []string{"*.md", "docs"}
	d.Payload = &descriptor.AppImageTreePayload{Kind: "appimage-tree", Exclude: exclude}
	if !IsExcludedPayloadEntry(d, "README.md") || !IsExcludedPayloadEntry(d, "docs") {
		t.Error("expected entries to be excluded")
	}
	if IsExcludedPayloadEntry(d, "bin") || IsExcludedPayloadEntry(d, "readme.txt") {
		t.Error("unexpected exclusion")
	}
}

func TestStageDebFilesWithTree(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "usr/bin/app", []byte("binary"))
	writeTestFile(t, payloadRoot, "usr/lib/Pi Agent/resources/server/desktop-server.cjs", []byte("server"))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.DebFilesPayload{
		Kind:  "deb-files",
		Files: []string{"usr/bin/app"},
		Trees: []descriptor.DebFilesTree{{Source: "usr/lib/Pi Agent", Target: "usr/lib/Pi Agent"}},
	}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "bin/app")); err != nil || string(data) != "binary" {
		t.Errorf("bin/app = (%q, %v)", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "usr/lib/Pi Agent/resources/server/desktop-server.cjs")); err != nil || string(data) != "server" {
		t.Errorf("tree file = (%q, %v)", data, err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "bin/usr")); !os.IsNotExist(err) {
		t.Error("tree leaked under bin")
	}
}

func TestStageDebFilesTabPathAndMissingTree(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "usr/bin/app", []byte("binary"))
	writeTestFile(t, payloadRoot, "usr/lib/a\tb/resources/node", []byte("node"))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.DebFilesPayload{
		Kind:  "deb-files",
		Files: []string{"usr/bin/app"},
		Trees: []descriptor.DebFilesTree{{Source: "usr/lib/a\tb", Target: "lib/a\tb"}},
	}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "lib/a\tb/resources/node")); err != nil || string(data) != "node" {
		t.Errorf("tab tree = (%q, %v)", data, err)
	}
	d.Payload.(*descriptor.DebFilesPayload).Trees = []descriptor.DebFilesTree{{Source: "usr/lib/missing", Target: "lib/missing"}}
	ws2 := stageWorkspace(t, d, payloadRoot)
	err := StagePayload(context.Background(), ws2)
	if err == nil || !strings.Contains(err.Error(), "Missing payload tree") {
		t.Errorf("missing tree error = %v", err)
	}
}

func TestStageDebTree(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "usr/bin/tool", []byte("tool"))
	writeTestFile(t, payloadRoot, "usr/bin/lib/libx.so", []byte("lib"))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.DebTreePayload{Kind: "deb-tree", Tree: "usr/bin"}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "bin/tool")); err != nil || string(data) != "tool" {
		t.Errorf("bin/tool = (%q, %v)", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "bin/lib/libx.so")); err != nil || string(data) != "lib" {
		t.Errorf("bin/lib/libx.so = (%q, %v)", data, err)
	}
}

func TestStageAppImageTreeRenameExcludeMoveUsr(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "launcher", []byte("#!/bin/sh\n"))
	writeTestFile(t, payloadRoot, "app.bin", elfBytes(62))
	writeTestFile(t, payloadRoot, "README.md", []byte("docs"))
	writeTestFile(t, payloadRoot, "usr/share/app/data.txt", []byte("data"))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.AppImageTreePayload{
		Kind:          "appimage-tree",
		Rename:        map[string]string{"launcher": "app"},
		Exclude:       []string{"*.md"},
		MoveUsrToRoot: true,
	}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "bin/app")); err != nil {
		t.Errorf("renamed launcher: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "bin/README.md")); !os.IsNotExist(err) {
		t.Error("excluded file staged")
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "usr/share/app/data.txt")); err != nil || string(data) != "data" {
		t.Errorf("usr tree = (%q, %v)", data, err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "bin/usr")); !os.IsNotExist(err) {
		t.Error("usr copied into bin")
	}
}

func TestStageAppImageTreeRejectsWrongELFArch(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "app", elfBytes(183))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.AppImageTreePayload{Kind: "appimage-tree"}
	ws := stageWorkspace(t, d, payloadRoot)
	err := StagePayload(context.Background(), ws)
	if err == nil || !strings.Contains(err.Error(), "is not x86_64") {
		t.Fatalf("error = %v", err)
	}
	var guard *guard.GuardViolationError
	if !errors.As(err, &guard) || guard.FailureMessage() != "payload binary "+filepath.Join(ws.AppDir, "bin/app")+" is not x86_64" {
		t.Errorf("guard error = %#v", err)
	}
}

func TestStageTarballTree(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "bundle/bin/zed", elfBytes(62))
	writeTestFile(t, payloadRoot, "bundle/libexec/zed-editor", elfBytes(62))
	writeTestFile(t, payloadRoot, "bundle/README.md", []byte("doc"))
	writeTestFile(t, payloadRoot, "bundle/share/app.txt", []byte("app"))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	exclude := []string{"*.md"}
	d.Payload = &descriptor.TarballTreePayload{Kind: "tarball-tree", Exclude: &exclude}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "bin/zed")); err != nil {
		t.Errorf("bin/zed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "libexec/zed-editor")); err != nil {
		t.Errorf("libexec/zed-editor: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.AppDir, "README.md")); !os.IsNotExist(err) {
		t.Error("excluded docs staged")
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "share/app.txt")); err != nil || string(data) != "app" {
		t.Errorf("share/app.txt = (%q, %v)", data, err)
	}
}

func TestStageTarballTreeTargetBinAndWrongArch(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "app/tool", []byte("tool"))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.TarballTreePayload{Kind: "tarball-tree", Root: "app", Target: "bin"}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(ws.AppDir, "bin/tool")); err != nil || string(data) != "tool" {
		t.Errorf("bin/tool = (%q, %v)", data, err)
	}
	writeTestFile(t, payloadRoot, "app/other", elfBytes(183))
	ws2 := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws2); err == nil || !strings.Contains(err.Error(), "is not x86_64") {
		t.Errorf("wrong arch error = %v", err)
	}
}

func TestStageTarballTreeRejectsLibexecWrongArch(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, payloadRoot, "bundle/bin/zed", elfBytes(62))
	writeTestFile(t, payloadRoot, "bundle/libexec/zed-editor", elfBytes(183))
	d := workspaceDescriptor()
	d.Icon.Size = "128x128"
	d.Payload = &descriptor.TarballTreePayload{Kind: "tarball-tree"}
	ws := stageWorkspace(t, d, payloadRoot)
	if err := StagePayload(context.Background(), ws); err == nil || !strings.Contains(err.Error(), "is not x86_64") {
		t.Errorf("libexec arch error = %v", err)
	}
}

func TestAssertDirELFArchChecksNestedFilesAndFullMachineValue(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "bin/resources/app.asar.unpacked/node", elfBytes(62))
	if err := AssertDirELFArch(root, "x86_64"); err != nil {
		t.Fatalf("valid nested ELF rejected: %v", err)
	}
	writeTestFile(t, root, "lib/deep/libbad.so", elfBytes(183))
	err := AssertDirELFArch(root, "x86_64")
	var guardErr *guard.GuardViolationError
	if !errors.As(err, &guardErr) || !strings.Contains(err.Error(), "is not x86_64") {
		t.Fatalf("nested wrong arch error = %v", err)
	}
	high := elfBytes(0x013e)
	writeTestFile(t, root, "lib/deep/libbad.so", high)
	if err := AssertDirELFArch(root, "x86_64"); err == nil {
		t.Fatal("ELF machine 0x013e was accepted as x86_64")
	}
	writeTestFile(t, root, "lib/deep/libbad.so", elfBytes(62))
	malformed := elfBytes(62)[:19]
	writeTestFile(t, root, "lib/deep/truncated.so", malformed)
	if err := AssertDirELFArch(root, "x86_64"); err == nil || !strings.Contains(err.Error(), "unsupported ELF header") {
		t.Fatalf("truncated ELF error = %v", err)
	}
}
