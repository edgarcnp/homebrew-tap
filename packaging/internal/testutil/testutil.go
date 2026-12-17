// Package testutil holds helpers shared by package tests.
package testutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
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

// ContractFixture returns one shared contract golden fixture.
func ContractFixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(RepoRoot(t), "packaging", "testdata", "contract", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
