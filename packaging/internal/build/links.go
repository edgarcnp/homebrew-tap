package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func logWriter(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}

func statExecutable(path string) (os.FileInfo, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	return info, isExecutable(info)
}

// ReconcileSharunSidecars re-points nested sharun hardlinks at bin/<name>.
func ReconcileSharunSidecars(appDir string, stderr io.Writer) error {
	sharunPath := filepath.Join(appDir, "sharun")
	sharunInfo, ok := statExecutable(sharunPath)
	if !ok {
		return nil
	}
	reconciled := 0
	binDir := filepath.Join(appDir, "bin")
	err := filepath.WalkDir(appDir, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || !os.SameFile(info, sharunInfo) {
			return nil
		}
		if filepath.Clean(current) == filepath.Clean(sharunPath) {
			return nil
		}
		relative, err := filepath.Rel(appDir, current)
		if err != nil {
			return err
		}
		name := filepath.Base(current)
		if filepath.Dir(current) == binDir {
			return nil
		}
		wrapper := filepath.Join(binDir, name)
		real := filepath.Join(appDir, "shared", "bin", name)
		wrapperInfo, wrapperErr := os.Stat(wrapper)
		_, realOK := statExecutable(real)
		if wrapperErr == nil && wrapperInfo.Mode().IsRegular() && os.SameFile(wrapperInfo, sharunInfo) && realOK {
			target, err := filepath.Rel(filepath.Dir(current), wrapper)
			if err != nil || target == "" {
				return fmt.Errorf("Failed to compute relative target for %s", relative)
			}
			if err := os.Remove(current); err != nil {
				return err
			}
			if err := os.Symlink(target, current); err != nil {
				return err
			}
			reconciled++
			fmt.Fprintf(logWriter(stderr), "[INFO] Relinked %s -> %s\n", relative, target)
			return nil
		}
		if strings.HasPrefix(relative, "bin"+string(filepath.Separator)) {
			return fmt.Errorf("Nested sharun wrapper %s has no bin/%s wrapper for shared/bin/%s; it would fail at runtime", relative, name, name)
		}
		return fmt.Errorf("sharun hardlink outside the legal slots (%s); only bin/<name> resolves shared/bin/%s", relative, name)
	})
	if err != nil {
		return err
	}
	if reconciled > 0 {
		fmt.Fprintf(logWriter(stderr), "[INFO] Reconciled %d nested sharun sidecar(s)\n", reconciled)
	}
	return nil
}

// LinkRuntimeTargets points declared runtime targets at their bin wrappers.
func LinkRuntimeTargets(appDir string, d *descriptor.AppImageDescriptor, stderr io.Writer) error {
	if d.QuickSharun.Targets == nil {
		return nil
	}
	sharunPath := filepath.Join(appDir, "sharun")
	sharunInfo, ok := statExecutable(sharunPath)
	if !ok {
		return nil
	}
	for _, target := range *d.QuickSharun.Targets {
		if target == "" {
			continue
		}
		destination, err := resolveInside(appDir, filepath.Join(appDir, target), "runtime target", false)
		if err != nil {
			return err
		}
		name := filepath.Base(target)
		wrapper := filepath.Join(appDir, "bin", name)
		real := filepath.Join(appDir, "shared", "bin", name)
		wrapperInfo, err := os.Stat(wrapper)
		if err != nil || !wrapperInfo.Mode().IsRegular() || !os.SameFile(wrapperInfo, sharunInfo) {
			return fmt.Errorf("Runtime target %s has no sharun wrapper at bin/%s", target, name)
		}
		if _, ok := statExecutable(real); !ok {
			return fmt.Errorf("Runtime target %s was not deployed to shared/bin/%s", target, name)
		}
		relative, err := filepath.Rel(filepath.Dir(destination), wrapper)
		if err != nil {
			return err
		}
		if info, err := os.Lstat(destination); err == nil {
			if info.IsDir() {
				return fmt.Errorf("Runtime target %s is a directory", target)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				if existing, err := os.Readlink(destination); err == nil && existing == relative {
					continue
				}
			}
		}
		if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := symlinkTargetInside(appDir, destination, relative); err != nil {
			return err
		}
		if err := os.Symlink(relative, destination); err != nil {
			return err
		}
		fmt.Fprintf(logWriter(stderr), "[INFO] Linked runtime target %s -> %s\n", target, relative)
	}
	return nil
}

var libexecNamePattern = regexp.MustCompile("^[A-Za-z0-9._+-]+$")

// ShimBundleLibexec replaces bundle binaries under libexec/ with shims.
func ShimBundleLibexec(appDir string, stderr io.Writer) error {
	sharunPath := filepath.Join(appDir, "sharun")
	sharunInfo, ok := statExecutable(sharunPath)
	if !ok {
		return nil
	}
	libexecDir := filepath.Join(appDir, "libexec")
	if info, err := os.Lstat(libexecDir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("Refusing symlinked or non-directory libexec: %s", libexecDir)
	}
	entries, err := os.ReadDir(libexecDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	const marker = "generated by the tapbuild pipeline: runs the bundled-loader wrapper"
	for _, entry := range entries {
		bundleBinary := filepath.Join(libexecDir, entry.Name())
		info, err := os.Lstat(bundleBinary)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := entry.Name()
		wrapper := filepath.Join(appDir, "bin", name)
		wrapperInfo, err := os.Stat(wrapper)
		if err != nil || !wrapperInfo.Mode().IsRegular() || !os.SameFile(wrapperInfo, sharunInfo) {
			continue
		}
		if !libexecNamePattern.MatchString(name) {
			return fmt.Errorf("Refusing unsafe libexec binary name: %s", name)
		}
		if _, ok := statExecutable(filepath.Join(appDir, "shared", "bin", name)); !ok {
			return fmt.Errorf("Missing shared/bin/%s for libexec/%s", name, name)
		}
		content, err := readFileInside(appDir, bundleBinary, "libexec binary")
		if err != nil {
			return err
		}
		if strings.Contains(string(content), marker) {
			continue
		}
		shim := "#!/bin/sh\n" +
			"# " + marker + "\n" +
			"set -e\n" +
			"appdir=$(cd -- \"$(dirname -- \"$0\")/..\" && pwd)\n" +
			"APPDIR=\"${appdir}\"\n" +
			"SHARUN_DIR=\"${appdir}\"\n" +
			"export APPDIR SHARUN_DIR\n" +
			"exec \"${appdir}/bin/" + name + "\" \"$@\"\n"
		if err := writeFileInside(appDir, bundleBinary, []byte(shim), 0o755); err != nil {
			return err
		}
		fmt.Fprintf(logWriter(stderr), "[INFO] Shimmed libexec/%s to run bin/%s under the bundled loader\n", name, name)
	}
	return nil
}
