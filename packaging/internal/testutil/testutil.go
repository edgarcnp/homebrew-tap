// Package testutil holds helpers shared by package tests.
package testutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
)

func repoRootFromSource() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("cannot locate testutil source")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..")), nil
}

// RepoRoot returns the tap checkout root.
func RepoRoot(t testing.TB) string {
	t.Helper()
	root, err := repoRootFromSource()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// ModuleRoot returns the packaging Go module root.
func ModuleRoot(t testing.TB) string {
	t.Helper()
	return filepath.Join(RepoRoot(t), "packaging")
}

// CaskVersion reads the pinned version of one cask in the repository.
func CaskVersion(t testing.TB, app string) string {
	t.Helper()
	state, err := cask.ReadCaskFile(filepath.Join(RepoRoot(t), "Casks", app+".rb"))
	if err != nil {
		t.Fatal(err)
	}
	return state.Version
}

// RepoWithBuilderPin returns a temporary tap root with the zed app and the
// given builder image pin, for tests that plan builds without reading the
// repository's current pin.
func RepoWithBuilderPin(t testing.TB, image string) string {
	t.Helper()
	root := t.TempDir()
	appsDir := filepath.Join(root, "packaging", "apps")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(RepoRoot(t), "packaging", "apps", "zed"), filepath.Join(appsDir, "zed")); err != nil {
		t.Fatal(err)
	}
	builderDir := filepath.Join(root, "packaging", "builder")
	if err := os.MkdirAll(builderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pins := "{\n  \"image\": \"" + image + "\"\n}\n"
	if err := os.WriteFile(filepath.Join(builderDir, "pins.json"), []byte(pins), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// ContractFixture returns one shared contract golden fixture.
func ContractFixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(RepoRoot(t), "packaging", "testdata", "contract", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
