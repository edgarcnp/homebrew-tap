package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

// Workspace owns the directories and pinned identity of one build.
type Workspace struct {
	RepoRoot       string
	AppID          string
	Descriptor     *descriptor.AppImageDescriptor
	PackageName    string
	LauncherName   string
	Architecture   arch.Architecture
	DebArch        string
	AppImageArch   string
	WorkDir        string
	DistDir        string
	AppDir         string
	MetadataPath   string
	PayloadPath    string
	PayloadRoot    string
	PackageVersion string
	Options        Options
	Runner         *Runner
	Stdout         io.Writer
	Stderr         io.Writer
	workDirOwned   bool
}

func cleanAbs(value string) (string, error) {
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}

// resolveRealPath resolves every symlink in the existing prefix of value and
// appends the remaining components unchanged.
func resolveRealPath(value string) (string, error) {
	normalized, err := cleanAbs(value)
	if err != nil {
		return "", err
	}
	current := normalized
	suffix := []string{}
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for index := len(suffix) - 1; index >= 0; index-- {
				resolved = filepath.Join(resolved, suffix[index])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if info, statErr := os.Lstat(current); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("path contains a dangling symlink: %s", current)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return normalized, nil
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

// ValidateAbsoluteOverride normalizes an absolute override path and refuses /.
func ValidateAbsoluteOverride(value, label string) (string, error) {
	if !filepath.IsAbs(value) {
		return "", fmt.Errorf("%s must be absolute: %s", label, value)
	}
	normalized, err := cleanAbs(value)
	if err != nil {
		return "", fmt.Errorf("cannot normalize %s: %s", label, value)
	}
	if normalized == string(filepath.Separator) {
		return "", fmt.Errorf("refusing %s=/", label)
	}
	resolved, err := resolveRealPath(normalized)
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s: %s", label, err)
	}
	if resolved == string(filepath.Separator) {
		return "", fmt.Errorf("refusing %s=/", label)
	}
	return resolved, nil
}

// ResolveAppDirOverride picks the AppDir inside DIST_DIR and enforces containment.
func ResolveAppDirOverride(repoDir, distDir, override string) (string, error) {
	normalizedDist, err := resolveRealPath(distDir)
	if err != nil {
		return "", fmt.Errorf("cannot normalize DIST_DIR: %s", distDir)
	}
	if normalizedDist == string(filepath.Separator) {
		return "", fmt.Errorf("refusing DIST_DIR=/")
	}
	if override != "" {
		if !filepath.IsAbs(override) {
			return "", fmt.Errorf("APPIMAGE_APPDIR_OVERRIDE must be absolute: %s", override)
		}
		normalized, err := resolveRealPath(override)
		if err != nil {
			return "", fmt.Errorf("cannot normalize APPIMAGE_APPDIR_OVERRIDE: %s", override)
		}
		rel, err := filepath.Rel(normalizedDist, normalized)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", fmt.Errorf("APPIMAGE_APPDIR_OVERRIDE must be inside DIST_DIR: %s", normalized)
		}
		if rel == "." {
			return "", fmt.Errorf("refusing to operate on suspicious APPIMAGE_APPDIR_OVERRIDE")
		}
		return normalized, nil
	}
	normalizedRepo, err := resolveRealPath(repoDir)
	if err != nil {
		return "", err
	}
	defaultDir := filepath.Join(normalizedDist, "appimage.AppDir")
	if defaultDir == normalizedRepo || defaultDir == normalizedDist {
		return "", fmt.Errorf("refusing to operate on suspicious APPDIR")
	}
	return defaultDir, nil
}

// ValidatePackageVersion enforces the version that reaches filenames and logs.
func ValidatePackageVersion(version string) error {
	if version == "" {
		return fmt.Errorf("PACKAGE_VERSION is empty")
	}
	if strings.ContainsAny(version, "/\\") {
		return fmt.Errorf("PACKAGE_VERSION contains path separator")
	}
	return nil
}

// TargetArchitecture maps TARGET_ARCH (or the host architecture) to the pipeline arch.
func TargetArchitecture(value string) (arch.Architecture, error) {
	if value == "" {
		value = runtime.GOARCH
	}
	return arch.ResolveArchitecture(value)
}

// LauncherName validates and returns the desktop entry name.
func LauncherName(d *descriptor.AppImageDescriptor) (string, error) {
	name := LauncherID(d)
	if !guard.AppID.MatchString(name) {
		return "", fmt.Errorf("unsafe desktop entry name: %s", name)
	}
	return name, nil
}

// InitWorkspace loads the build environment for one descriptor.
func InitWorkspace(repo repo.Repo, d *descriptor.AppImageDescriptor, stdout, stderr io.Writer, options Options) (*Workspace, error) {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	if d == nil {
		return nil, fmt.Errorf("appimage descriptor is missing")
	}
	launcher, err := LauncherName(d)
	if err != nil {
		return nil, err
	}
	architecture, err := TargetArchitecture(options.TargetArch)
	if err != nil {
		return nil, err
	}
	repoRoot, err := cleanAbs(repo.Root)
	if err != nil {
		return nil, err
	}
	ws := &Workspace{
		RepoRoot:     repoRoot,
		AppID:        d.ID,
		Descriptor:   d,
		PackageName:  d.Cask,
		LauncherName: launcher,
		Architecture: architecture,
		DebArch:      string(architecture),
		AppImageArch: arch.AppImageArch[architecture],
		Options:      options,
		Stdout:       stdout,
		Stderr:       stderr,
	}
	ws.Runner = &Runner{Stdout: stdout, Stderr: stderr}

	if override := options.WorkDirOverride; override != "" {
		normalized, err := ValidateAbsoluteOverride(override, "WORK_DIR_OVERRIDE")
		if err != nil {
			return nil, err
		}
		ws.WorkDir = normalized
	} else {
		workDir, err := os.MkdirTemp("", d.ID+"-build.")
		if err != nil {
			return nil, fmt.Errorf("mktemp failed: %w", err)
		}
		ws.WorkDir = workDir
		ws.workDirOwned = true
	}
	success := false
	defer func() {
		if !success && ws.workDirOwned {
			_ = os.RemoveAll(ws.WorkDir)
		}
	}()

	if override := options.DistDirOverride; override != "" {
		normalized, err := ValidateAbsoluteOverride(override, "DIST_DIR_OVERRIDE")
		if err != nil {
			return nil, err
		}
		ws.DistDir = normalized
	} else {
		ws.DistDir = filepath.Join(repoRoot, "dist")
	}
	ws.AppDir, err = ResolveAppDirOverride(repoRoot, ws.DistDir, options.AppDirOverride)
	if err != nil {
		return nil, err
	}
	ws.PackageVersion = options.PackageVersion
	if ws.PackageVersion != "" {
		if err := ValidatePackageVersion(ws.PackageVersion); err != nil {
			return nil, err
		}
	}
	ws.MetadataPath = filepath.Join(ws.WorkDir, "metadata.json")
	fmt.Fprintf(stderr, "[INFO] Building %s for %s (descriptor from packaging/apps/%s/app.json)\n", d.ID, ws.DebArch, d.ID)
	success = true
	return ws, nil
}

// Close removes an auto-created work directory; caller-owned overrides stay.
func (ws *Workspace) Close() error {
	if ws == nil || !ws.workDirOwned || ws.WorkDir == "" {
		return nil
	}
	ws.workDirOwned = false
	return os.RemoveAll(ws.WorkDir)
}
