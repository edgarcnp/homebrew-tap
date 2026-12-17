package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	_ = os.Remove(destination)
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

// copyPath copies a file, directory or symlink preserving its type and mode,
// like cp -a for one entry.
func copyPath(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(source)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		_ = os.Remove(destination)
		return os.Symlink(target, destination)
	case info.IsDir():
		if err := os.MkdirAll(destination, info.Mode().Perm()); err != nil {
			return err
		}
		_ = os.Chmod(destination, info.Mode().Perm())
		return copyDirContents(source, destination)
	case info.Mode().IsRegular():
		return copyFileContents(source, destination, info.Mode().Perm())
	default:
		return fmt.Errorf("unsupported file type for %s", source)
	}
}

// copyDirContents merges source's contents into destination, like cp -aT.
func copyDirContents(source, destination string) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := copyPath(filepath.Join(source, entry.Name()), filepath.Join(destination, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}
