package repo

import (
	"fmt"
	"os"
	"path/filepath"
)

// Repo is a resolved tap checkout root.
type Repo struct {
	Root string
}

func isRepoRoot(dir string) bool {
	apps, err := os.Stat(filepath.Join(dir, "packaging", "apps"))
	if err != nil || !apps.IsDir() {
		return false
	}
	casks, err := os.Stat(filepath.Join(dir, "Casks"))
	return err == nil && casks.IsDir()
}

// ResolveRepo implements --repo > TAPBUILD_REPO_ROOT > walk up from cwd.
func ResolveRepo(explicit, envRoot, cwd string) (Repo, error) {
	requested := explicit
	if requested == "" {
		requested = envRoot
	}
	if requested != "" {
		if !filepath.IsAbs(requested) {
			requested = filepath.Join(cwd, requested)
		}
		abs, err := filepath.Abs(requested)
		if err != nil {
			return Repo{}, err
		}
		return Repo{Root: filepath.Clean(abs)}, nil
	}
	dir := filepath.Clean(cwd)
	for {
		if isRepoRoot(dir) {
			return Repo{Root: dir}, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return Repo{}, fmt.Errorf("cannot locate repository root from %s (no packaging/apps and Casks above it)", cwd)
}

// DiscoverRepo resolves the repo root from the process environment and cwd.
func DiscoverRepo(explicit string) (Repo, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Repo{}, err
	}
	return ResolveRepo(explicit, os.Getenv("TAPBUILD_REPO_ROOT"), cwd)
}

func (r Repo) PackagingDir() string { return filepath.Join(r.Root, "packaging") }
func (r Repo) AppsDir() string      { return filepath.Join(r.PackagingDir(), "apps") }
func (r Repo) FontsDir() string     { return filepath.Join(r.PackagingDir(), "fonts") }
func (r Repo) CasksDir() string     { return filepath.Join(r.Root, "Casks") }
func (r Repo) AppDir(app string) string {
	return filepath.Join(r.AppsDir(), app)
}

// DescriptorPath returns the app.json path for root "apps" or "fonts".
func (r Repo) DescriptorPath(app, root string) string {
	base := r.AppsDir()
	if root == "fonts" {
		base = r.FontsDir()
	}
	return filepath.Join(base, app, "app.json")
}

func (r Repo) CaskPath(cask string) string {
	return filepath.Join(r.CasksDir(), cask+".rb")
}
