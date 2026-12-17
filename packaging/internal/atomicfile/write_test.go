package atomicfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
)

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "out.json")
	if err := atomicfile.Write(file, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.Write(file, []byte("second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "second\n" {
		t.Fatalf("content = %q, %v", data, err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 644", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("leftover temp files: %v", entries)
	}
}
