package repo_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

func TestRepoRootResolution(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packaging", "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Casks"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "packaging", "apps", "zed")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := repo.ResolveRepo("", "", nested)
	if err != nil || resolved.Root != root {
		t.Fatalf("ResolveRepo walk-up = %+v, %v; want %q", resolved, err, root)
	}
	other := t.TempDir()
	if resolved, err := repo.ResolveRepo(other, "", nested); err != nil || resolved.Root != other {
		t.Fatalf("ResolveRepo explicit = %+v, %v; want %q", resolved, err, other)
	}
	if resolved, err := repo.ResolveRepo("", root, other); err != nil || resolved.Root != root {
		t.Fatalf("ResolveRepo env = %+v, %v; want %q", resolved, err, root)
	}
	if _, err := repo.ResolveRepo("", "", other); err == nil {
		t.Error("ResolveRepo outside repo should fail")
	}
	if got, want := resolved.DescriptorPath("zed", "apps"), filepath.Join(root, "packaging", "apps", "zed", "app.json"); got != want {
		t.Errorf("DescriptorPath = %q, want %q", got, want)
	}
	if got, want := resolved.CaskPath("zed"), filepath.Join(root, "Casks", "zed.rb"); got != want {
		t.Errorf("CaskPath = %q, want %q", got, want)
	}
}
