package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveInsideRejectsSymlinkedParents(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "bin")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveInside(root, filepath.Join(root, "bin", "app"), "write", false); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlinked parent error = %v", err)
	}
	if err := writeFileInside(root, filepath.Join(root, "bin", "app"), []byte("x"), 0o644); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("write through symlink error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "app")); !os.IsNotExist(err) {
		t.Errorf("write escaped root")
	}
	if _, err := ensureDirInside(root, filepath.Join(root, "bin", "sub"), "dir"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("mkdir through symlink error = %v", err)
	}
}

func TestCopyPathRejectsEscapingSymlinksAndDirectoryReplacement(t *testing.T) {
	source := t.TempDir()
	root := t.TempDir()
	if err := os.Symlink("/etc/passwd", filepath.Join(source, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := copyPath(filepath.Join(source, "escape"), filepath.Join(root, "escape"), root); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("escaping symlink error = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "escape")); !os.IsNotExist(err) {
		t.Errorf("escaping symlink was created")
	}

	dirSource := filepath.Join(source, "tree")
	if err := os.MkdirAll(dirSource, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirSource, "file"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "tree")
	if err := os.WriteFile(destination, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyPath(dirSource, destination, root); err == nil || !strings.Contains(err.Error(), "refusing to replace") {
		t.Errorf("directory replacement error = %v", err)
	}
	if data, err := os.ReadFile(destination); err != nil || string(data) != "existing" {
		t.Errorf("destination = (%q, %v), want existing", data, err)
	}
}
