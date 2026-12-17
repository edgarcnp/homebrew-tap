package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/fsutil"
)

func isExecutable(info os.FileInfo) bool {
	return info != nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0
}

func copyFileContents(source, destination string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
		return err
	}
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(destination, mode)
}

// resolveInside verifies that target is lexically inside root and that no
// existing parent component is a symlink. When checkFinal is true, target
// itself must not be a symlink either.
func resolveInside(root, target, label string, checkFinal bool) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)
	if info, err := os.Lstat(rootAbs); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s root is a symlink: %s", label, rootAbs)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	targetAbs = filepath.Clean(targetAbs)
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s path escapes %s: %s", label, rootAbs, target)
	}
	if rel == "." {
		return targetAbs, nil
	}
	parts := strings.Split(rel, string(filepath.Separator))
	current := rootAbs
	for index, part := range parts {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		if !checkFinal && index == len(parts)-1 {
			break
		}
		info, err := os.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				break
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s path contains a symlink: %s", label, current)
		}
	}
	return targetAbs, nil
}

func readFileInside(root, target, label string) ([]byte, error) {
	full, err := resolveInside(root, target, label, true)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(full)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file: %s", label, full)
	}
	return os.ReadFile(full)
}

func writeFileInside(root, target string, data []byte, mode os.FileMode) error {
	full, err := resolveInside(root, target, "write", false)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if _, err := resolveInside(root, full, "write", false); err != nil {
		return err
	}
	if info, err := os.Lstat(full); err == nil {
		if info.IsDir() {
			return fmt.Errorf("write target is a directory: %s", full)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := fsutil.WriteFileAtomic(full, data, mode); err != nil {
		return err
	}
	return os.Chmod(full, mode)
}

func ensureDirInside(root, target, label string) (string, error) {
	full, err := resolveInside(root, target, label, true)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(full, 0o755); err != nil {
		return "", err
	}
	if _, err := resolveInside(root, full, label, true); err != nil {
		return "", err
	}
	return full, nil
}

func symlinkTargetInside(root, destination, target string) error {
	var resolved string
	if filepath.IsAbs(target) {
		resolved = filepath.Clean(target)
	} else {
		resolved = filepath.Clean(filepath.Join(filepath.Dir(destination), target))
	}
	_, err := resolveInside(root, resolved, "symlink target", false)
	return err
}

// copyPath copies a file, directory or symlink preserving its type and mode,
// like cp -a for one entry. Destinations are confined to root and may not
// replace pre-created directories or follow symlinked parents.
func copyPath(source, destination, root string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	fullDestination, err := resolveInside(root, destination, "destination", false)
	if err != nil {
		return err
	}
	if existing, err := os.Lstat(fullDestination); err == nil {
		switch {
		case info.Mode()&os.ModeSymlink != 0 || !info.IsDir():
			if existing.IsDir() {
				return fmt.Errorf("refusing to replace directory %s with %s", fullDestination, source)
			}
			if existing.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to replace symlink %s", fullDestination)
			}
			if !existing.Mode().IsRegular() {
				return fmt.Errorf("refusing to replace non-regular file %s", fullDestination)
			}
		default:
			if existing.Mode()&os.ModeSymlink != 0 || !existing.IsDir() {
				return fmt.Errorf("refusing to replace non-directory %s with directory %s", fullDestination, source)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(source)
		if err != nil {
			return err
		}
		if err := symlinkTargetInside(root, fullDestination, target); err != nil {
			return fmt.Errorf("refusing symlink %s -> %s: %w", source, target, err)
		}
		if err := os.MkdirAll(filepath.Dir(fullDestination), 0o755); err != nil {
			return err
		}
		if err := os.Remove(fullDestination); err != nil && !os.IsNotExist(err) {
			return err
		}
		return os.Symlink(target, fullDestination)
	case info.IsDir():
		if err := os.MkdirAll(fullDestination, info.Mode().Perm()); err != nil {
			return err
		}
		if err := os.Chmod(fullDestination, info.Mode().Perm()); err != nil {
			return err
		}
		return copyDirContents(source, fullDestination, root)
	case info.Mode().IsRegular():
		return copyFileContents(source, fullDestination, info.Mode().Perm())
	default:
		return fmt.Errorf("unsupported file type for %s", source)
	}
}

// copyDirContents merges source's contents into destination, like cp -aT.
func copyDirContents(source, destination, root string) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := copyPath(filepath.Join(source, entry.Name()), filepath.Join(destination, entry.Name()), root); err != nil {
			return err
		}
	}
	return nil
}
