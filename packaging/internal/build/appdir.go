package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// LinkAppDirEntries creates the descriptor's relative AppDir symlinks.
func LinkAppDirEntries(appDir string, d *descriptor.AppImageDescriptor, stderr io.Writer) error {
	for _, link := range d.AppDirLinks {
		if link.Link == "" {
			continue
		}
		full := filepath.Join(appDir, link.Link)
		if _, err := os.Lstat(full); err == nil {
			return fmt.Errorf("AppDir link already exists: %s", link.Link)
		}
		targetFull := filepath.Join(appDir, link.Target)
		if _, err := os.Stat(targetFull); err != nil {
			return fmt.Errorf("Missing AppDir link target: %s", link.Target)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		relative, err := filepath.Rel(filepath.Dir(full), targetFull)
		if err != nil || relative == "" {
			return fmt.Errorf("Failed to compute relative target for %s", link.Link)
		}
		if err := os.Symlink(relative, full); err != nil {
			return err
		}
		fmt.Fprintf(logWriter(stderr), "[INFO] Linked %s -> %s\n", link.Link, relative)
	}
	return nil
}

// StashHostHelpers copies host-runnable helpers aside before quick-sharun.
func StashHostHelpers(appDir, workDir string, helpers []string) error {
	if len(helpers) == 0 {
		return nil
	}
	stashDir := filepath.Join(workDir, "host-helpers")
	for _, helper := range helpers {
		if helper == "" {
			continue
		}
		source := filepath.Join(appDir, helper)
		info, err := os.Stat(source)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("Missing host helper %s: %s", helper, source)
		}
		if err := copyPath(source, filepath.Join(stashDir, helper)); err != nil {
			return err
		}
		name := filepath.Base(helper)
		top := filepath.Join(appDir, "bin", name)
		if _, err := os.Stat(top); os.IsNotExist(err) {
			if err := os.MkdirAll(stashDir, 0o755); err != nil {
				return err
			}
			file, err := os.OpenFile(filepath.Join(stashDir, ".auto-tops"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
			if err != nil {
				return err
			}
			if _, err := file.WriteString(name + "\n"); err != nil {
				_ = file.Close()
				return err
			}
			if err := file.Close(); err != nil {
				return err
			}
		}
	}
	return nil
}

// RestoreHostHelpers puts pristine helpers back and removes auto wrappers.
func RestoreHostHelpers(appDir, workDir string, helpers []string, stderr io.Writer) error {
	if len(helpers) == 0 {
		return nil
	}
	stashDir := filepath.Join(workDir, "host-helpers")
	if info, err := os.Stat(stashDir); err != nil || !info.IsDir() {
		return nil
	}
	autoTops := map[string]bool{}
	if data, err := os.ReadFile(filepath.Join(stashDir, ".auto-tops")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if line != "" {
				autoTops[line] = true
			}
		}
	}
	sharunPath := filepath.Join(appDir, "sharun")
	sharunInfo, _ := os.Stat(sharunPath)
	for _, helper := range helpers {
		if helper == "" {
			continue
		}
		dest := filepath.Join(appDir, helper)
		stashed := filepath.Join(stashDir, helper)
		if info, err := os.Stat(stashed); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("Missing stashed host helper: %s", helper)
		}
		if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := copyPath(stashed, dest); err != nil {
			return err
		}
		if err := os.Chmod(dest, 0o755); err != nil {
			return err
		}
		if _, ok := statExecutable(dest); !ok {
			return fmt.Errorf("Restored host helper is not executable: %s", helper)
		}
		if sharunInfo != nil {
			if destInfo, err := os.Stat(dest); err == nil && os.SameFile(destInfo, sharunInfo) {
				return fmt.Errorf("Restored host helper is still a sharun wrapper: %s", helper)
			}
		}
		name := filepath.Base(helper)
		top := filepath.Join(appDir, "bin", name)
		real := filepath.Join(appDir, "shared", "bin", name)
		if autoTops[name] {
			if _, err := os.Stat(top); err == nil {
				topInfo, topErr := os.Stat(top)
				if topErr == nil && sharunInfo != nil && os.SameFile(topInfo, sharunInfo) {
					if err := os.Remove(top); err != nil {
						return err
					}
					fmt.Fprintf(logWriter(stderr), "[INFO] Removed auto-created sharun wrapper bin/%s\n", name)
				} else {
					return fmt.Errorf("Refusing to remove non-sharun top-level file bin/%s", name)
				}
			}
			if _, err := os.Stat(real); err == nil {
				if err := os.Remove(real); err != nil {
					return err
				}
				fmt.Fprintf(logWriter(stderr), "[INFO] Removed sharun duplicate shared/bin/%s\n", name)
			}
		}
	}
	return nil
}
