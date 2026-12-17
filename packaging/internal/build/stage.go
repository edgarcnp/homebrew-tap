package build

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

// PayloadTarballRoot returns the staged directory inside a tarball payload.
func PayloadTarballRoot(d *descriptor.AppImageDescriptor, payloadRoot string) (string, error) {
	if d.Payload.TarballTree != nil && d.Payload.TarballTree.Root != "" {
		return d.Payload.TarballTree.Root, nil
	}
	entries, err := os.ReadDir(payloadRoot)
	if err != nil {
		return "", err
	}
	if len(entries) != 1 {
		return "", fmt.Errorf("Tarball payload must have exactly one top-level directory, or declare payload.root")
	}
	info, err := os.Lstat(filepath.Join(payloadRoot, entries[0].Name()))
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("Tarball payload must have exactly one top-level directory, or declare payload.root")
	}
	return entries[0].Name(), nil
}

// IsExcludedPayloadEntry reports whether an entry name matches payload.exclude.
func IsExcludedPayloadEntry(d *descriptor.AppImageDescriptor, name string) bool {
	var patterns []string
	switch d.Payload.Kind {
	case "appimage-tree":
		if d.Payload.AppImageTree != nil {
			patterns = d.Payload.AppImageTree.Exclude
		}
	case "tarball-tree":
		if d.Payload.TarballTree != nil && d.Payload.TarballTree.Exclude != nil {
			patterns = *d.Payload.TarballTree.Exclude
		}
	}
	for _, pattern := range patterns {
		if pattern == "" {
			continue
		}
		if matched, err := filepath.Match(pattern, name); err == nil && matched {
			return true
		}
	}
	return false
}

func elfMachineForAppImageArch(appimageArch string) (byte, error) {
	switch appimageArch {
	case "x86_64":
		return 62, nil
	case "aarch64":
		return 183, nil
	default:
		return 0, fmt.Errorf("No ELF machine mapping for AppImage arch %s", appimageArch)
	}
}

// AssertDirELFArch checks every top-level ELF in dir for the requested machine.
func AssertDirELFArch(dir, appimageArch string) error {
	expected, err := elfMachineForAppImageArch(appimageArch)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		entry := filepath.Join(dir, name)
		info, err := os.Lstat(entry)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		file, err := os.Open(entry)
		if err != nil {
			return err
		}
		var header [20]byte
		n, readErr := file.ReadAt(header[:], 0)
		_ = file.Close()
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if n < 4 || string(header[:4]) != "\x7fELF" {
			continue
		}
		machine := byte(0)
		if n > 18 {
			machine = header[18]
		}
		if machine != expected {
			return &guard.GuardViolationError{
				Message:  fmt.Sprintf("Payload binary %s is not %s (ELF machine %d)", entry, appimageArch, machine),
				Fragment: fmt.Sprintf("payload binary %s is not %s", entry, appimageArch),
			}
		}
	}
	return nil
}

func topLevelEntries(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, filepath.Join(root, entry.Name()))
	}
	sort.Strings(paths)
	return paths, nil
}

// StagePayload recreates AppDir from the extracted payload.
func StagePayload(ctx context.Context, ws *Workspace) error {
	d := ws.Descriptor
	if err := os.RemoveAll(ws.AppDir); err != nil {
		return err
	}
	iconSize := d.Icon.Size
	dirs := []string{
		filepath.Join(ws.AppDir, "bin"),
		filepath.Join(ws.AppDir, "share", "applications"),
		filepath.Join(ws.AppDir, "share", "icons", "hicolor", iconSize, "apps"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	payloadRoot := ws.PayloadRoot
	switch d.Payload.Kind {
	case "deb-tree":
		tree := ""
		if d.Payload.DebTree != nil {
			tree = d.Payload.DebTree.Tree
		}
		source := filepath.Join(payloadRoot, tree)
		if info, err := os.Lstat(source); err != nil || !info.IsDir() {
			return fmt.Errorf("Missing payload tree: %s", source)
		}
		return copyDirContents(source, filepath.Join(ws.AppDir, "bin"), ws.AppDir)
	case "deb-files":
		if d.Payload.DebFiles == nil {
			return fmt.Errorf("deb-files payload is missing")
		}
		for _, file := range d.Payload.DebFiles.Files {
			source := filepath.Join(payloadRoot, file)
			if info, err := os.Lstat(source); err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("Missing payload file %s: %s", file, source)
			}
			if err := copyPath(source, filepath.Join(ws.AppDir, "bin", filepath.Base(file)), ws.AppDir); err != nil {
				return err
			}
		}
		for _, tree := range d.Payload.DebFiles.Trees {
			source := filepath.Join(payloadRoot, tree.Source)
			if info, err := os.Lstat(source); err != nil || !info.IsDir() {
				return fmt.Errorf("Missing payload tree: %s", source)
			}
			destination, err := ensureDirInside(ws.AppDir, filepath.Join(ws.AppDir, tree.Target), "payload tree target")
			if err != nil {
				return err
			}
			if err := copyDirContents(source, destination, ws.AppDir); err != nil {
				return err
			}
		}
		return nil
	case "appimage-tree":
		payload := d.Payload.AppImageTree
		if payload == nil {
			return fmt.Errorf("appimage-tree payload is missing")
		}
		entries, err := topLevelEntries(payloadRoot)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := filepath.Base(entry)
			if IsExcludedPayloadEntry(d, name) {
				continue
			}
			if name == "usr" && payload.MoveUsrToRoot {
				continue
			}
			target := payload.Rename[name]
			if target != "" {
				if err := copyPath(entry, filepath.Join(ws.AppDir, "bin", target), ws.AppDir); err != nil {
					return err
				}
			} else if err := copyPath(entry, filepath.Join(ws.AppDir, "bin", name), ws.AppDir); err != nil {
				return err
			}
		}
		if payload.MoveUsrToRoot {
			if err := copyPath(filepath.Join(payloadRoot, "usr"), filepath.Join(ws.AppDir, "usr"), ws.AppDir); err != nil {
				return err
			}
		}
		return AssertDirELFArch(filepath.Join(ws.AppDir, "bin"), ws.AppImageArch)
	case "tarball-tree":
		root, err := PayloadTarballRoot(d, payloadRoot)
		if err != nil {
			return err
		}
		sourceDir := filepath.Join(payloadRoot, root)
		if info, err := os.Lstat(sourceDir); err != nil || !info.IsDir() {
			return fmt.Errorf("Missing payload tree: %s", sourceDir)
		}
		target := "root"
		if d.Payload.TarballTree != nil && d.Payload.TarballTree.Target != "" {
			target = d.Payload.TarballTree.Target
		}
		destination := ""
		switch target {
		case "root":
			destination = ws.AppDir
		case "bin":
			destination = filepath.Join(ws.AppDir, "bin")
		default:
			return fmt.Errorf("Unknown tarball target in descriptor: %s", target)
		}
		entries, err := topLevelEntries(sourceDir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := filepath.Base(entry)
			if IsExcludedPayloadEntry(d, name) {
				continue
			}
			if err := copyPath(entry, filepath.Join(destination, name), ws.AppDir); err != nil {
				return err
			}
		}
		if err := AssertDirELFArch(filepath.Join(ws.AppDir, "bin"), ws.AppImageArch); err != nil {
			return err
		}
		if info, err := os.Lstat(filepath.Join(ws.AppDir, "libexec")); err == nil && info.IsDir() {
			return AssertDirELFArch(filepath.Join(ws.AppDir, "libexec"), ws.AppImageArch)
		}
		return nil
	default:
		return fmt.Errorf("Unknown payload kind in descriptor: %s", d.Payload.Kind)
	}
}
