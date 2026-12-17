package build

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

func workspaceDescriptor() *descriptor.AppImageDescriptor {
	return &descriptor.AppImageDescriptor{
		Kind:            "appimage",
		ID:              "gitcomet",
		AppName:         "GitComet",
		DisplayName:     "GitComet",
		Comment:         "Git client",
		Cask:            "gitcomet",
		AssetPrefix:     "gitcomet",
		TagPrefix:       "gitcomet-v",
		SourceRepo:      "edgarcnp/homebrew-tap",
		SourceOwner:     "edgarcnp",
		SourceDir:       "packaging/apps/gitcomet",
		BuildCommand:    "./build.sh",
		DebloatArgs:     "--add-common",
		Architectures:   []string{"amd64", "arm64"},
		BinaryTargets:   []string{"gitcomet"},
		DesktopTemplate: "templates/gitcomet.desktop",
		WaylandOnly:     true,
		Updater:         descriptor.UpdaterConfig{},
	}
}

func TestValidateAbsoluteOverride(t *testing.T) {
	normalized, err := ValidateAbsoluteOverride("/tmp/../tmp", "TEST")
	if err != nil || normalized != "/tmp" {
		t.Errorf("normalize = (%q, %v)", normalized, err)
	}
	if _, err := ValidateAbsoluteOverride("relative/path", "TEST"); err == nil || !strings.Contains(err.Error(), "TEST must be absolute") {
		t.Errorf("relative error = %v", err)
	}
	if _, err := ValidateAbsoluteOverride("/tmp/..", "TEST"); err == nil || !strings.Contains(err.Error(), "refusing TEST=/") {
		t.Errorf("root error = %v", err)
	}
}

func TestResolveAppDirOverrideSymlinks(t *testing.T) {
	dir := t.TempDir()
	realDist := filepath.Join(dir, "real-dist")
	if err := os.MkdirAll(realDist, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDist := filepath.Join(dir, "dist-link")
	if err := os.Symlink(realDist, linkDist); err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveAppDirOverride(dir, linkDist, filepath.Join(linkDist, "appdir"))
	if err != nil {
		t.Fatal(err)
	}
	if resolved != filepath.Join(realDist, "appdir") {
		t.Errorf("resolved override = %q, want %q", resolved, filepath.Join(realDist, "appdir"))
	}
	rootLink := filepath.Join(dir, "root-link")
	if err := os.Symlink("/", rootLink); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateAbsoluteOverride(rootLink, "TEST"); err == nil || !strings.Contains(err.Error(), "refusing TEST=/") {
		t.Errorf("symlink to root error = %v", err)
	}
}

func TestResolveAppDirOverride(t *testing.T) {
	repoDir := "/repo"
	distDir := "/repo/dist"
	appdir, err := ResolveAppDirOverride(repoDir, distDir, distDir+"/build/../appdir")
	if err != nil || appdir != distDir+"/appdir" {
		t.Errorf("normalized override = (%q, %v)", appdir, err)
	}
	if _, err := ResolveAppDirOverride(repoDir, distDir, distDir+"/../outside"); err == nil || !strings.Contains(err.Error(), "must be inside DIST_DIR") {
		t.Errorf("escape error = %v", err)
	}
	if _, err := ResolveAppDirOverride(repoDir, distDir, distDir); err == nil || !strings.Contains(err.Error(), "suspicious APPIMAGE_APPDIR_OVERRIDE") {
		t.Errorf("same dist error = %v", err)
	}
	if _, err := ResolveAppDirOverride(repoDir, distDir, "relative/appdir"); err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Errorf("relative error = %v", err)
	}
	defaultDir, err := ResolveAppDirOverride(repoDir, distDir, "")
	if err != nil || defaultDir != distDir+"/appimage.AppDir" {
		t.Errorf("default = (%q, %v)", defaultDir, err)
	}
}

func TestValidatePackageVersion(t *testing.T) {
	if err := ValidatePackageVersion("1.2.3"); err != nil {
		t.Errorf("valid version = %v", err)
	}
	if err := ValidatePackageVersion(""); err == nil || !strings.Contains(err.Error(), "PACKAGE_VERSION is empty") {
		t.Errorf("empty version = %v", err)
	}
	if err := ValidatePackageVersion("1/2"); err == nil || !strings.Contains(err.Error(), "path separator") {
		t.Errorf("separator version = %v", err)
	}
}

func TestTargetArchitecture(t *testing.T) {
	architecture, err := TargetArchitecture("x86_64")
	if err != nil || architecture != arch.Amd64 {
		t.Errorf("x86_64 = (%q, %v)", architecture, err)
	}
	architecture, err = TargetArchitecture("aarch64")
	if err != nil || architecture != arch.Arm64 {
		t.Errorf("aarch64 = (%q, %v)", architecture, err)
	}
	if _, err := TargetArchitecture("riscv64"); err == nil || !strings.Contains(err.Error(), "Unsupported AppImage architecture") {
		t.Errorf("riscv64 error = %v", err)
	}
	if _, err := TargetArchitecture(""); err != nil {
		t.Errorf("default architecture = %v", err)
	}
}

func TestLauncherName(t *testing.T) {
	app := workspaceDescriptor()
	if name, err := LauncherName(app); err != nil || name != "gitcomet" {
		t.Errorf("launcher = (%q, %v)", name, err)
	}
	app.DesktopID = "gitcomet-ide"
	if name, err := LauncherName(app); err != nil || name != "gitcomet-ide" {
		t.Errorf("desktopId launcher = (%q, %v)", name, err)
	}
	app.DesktopID = "../evil"
	if _, err := LauncherName(app); err == nil || !strings.Contains(err.Error(), "unsafe desktop entry name: ../evil") {
		t.Errorf("unsafe launcher error = %v", err)
	}
}

func TestInitWorkspaceDefaultsAndCleanup(t *testing.T) {
	repoRoot := t.TempDir()
	t.Setenv("TARGET_ARCH", "amd64")
	t.Setenv("PACKAGE_VERSION", "1.2.3")
	t.Setenv("WORK_DIR_OVERRIDE", "")
	t.Setenv("DIST_DIR_OVERRIDE", "")
	t.Setenv("APPIMAGE_APPDIR_OVERRIDE", "")
	var stdout, stderr bytes.Buffer
	ws, err := InitWorkspace(repo.Repo{Root: repoRoot}, workspaceDescriptor(), &stdout, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if ws.PackageName != "gitcomet" || ws.LauncherName != "gitcomet" || ws.DebArch != "amd64" || ws.AppImageArch != "x86_64" {
		t.Errorf("workspace identity = %+v", ws)
	}
	if ws.DistDir != filepath.Join(repoRoot, "dist") || ws.AppDir != filepath.Join(repoRoot, "dist", "appimage.AppDir") {
		t.Errorf("workspace dirs = dist %q appdir %q", ws.DistDir, ws.AppDir)
	}
	if ws.PackageVersion != "1.2.3" || ws.MetadataPath != filepath.Join(ws.WorkDir, "metadata.json") {
		t.Errorf("workspace version/metadata = %+v", ws)
	}
	if !strings.Contains(stderr.String(), "[INFO] Building gitcomet for amd64") {
		t.Errorf("init log = %q", stderr.String())
	}
	workDir := ws.WorkDir
	if err := ws.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Errorf("owned work dir survived Close: %v", err)
	}
}

func TestInitWorkspaceOverrides(t *testing.T) {
	repoRoot := t.TempDir()
	workDir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	distDir := filepath.Join(t.TempDir(), "dist")
	appdir := filepath.Join(distDir, "custom.AppDir")
	t.Setenv("TARGET_ARCH", "arm64")
	t.Setenv("PACKAGE_VERSION", "1.0.0")
	t.Setenv("WORK_DIR_OVERRIDE", workDir)
	t.Setenv("DIST_DIR_OVERRIDE", distDir)
	t.Setenv("APPIMAGE_APPDIR_OVERRIDE", appdir)
	var stdout, stderr bytes.Buffer
	ws, err := InitWorkspace(repo.Repo{Root: repoRoot}, workspaceDescriptor(), &stdout, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if ws.WorkDir != workDir || ws.DistDir != distDir || ws.AppDir != appdir || ws.AppImageArch != "aarch64" {
		t.Errorf("overrides = %+v", ws)
	}
	if err := ws.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(workDir); err != nil {
		t.Errorf("caller-owned work dir removed: %v", err)
	}
}
