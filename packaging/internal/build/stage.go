package build

import (
	"context"
	"encoding/binary"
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
	if payload, ok := d.Payload.(*descriptor.TarballTreePayload); ok && payload != nil && payload.Root != "" {
		return payload.Root, nil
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
	switch payload := d.Payload.(type) {
	case *descriptor.AppImageTreePayload:
		if payload != nil {
			patterns = payload.Exclude
		}
	case *descriptor.TarballTreePayload:
		if payload != nil && payload.Exclude != nil {
			patterns = *payload.Exclude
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

func elfMachineForAppImageArch(appimageArch string) (uint16, error) {
	switch appimageArch {
	case "x86_64":
		return 62, nil
	case "aarch64":
		return 183, nil
	default:
		return 0, fmt.Errorf("No ELF machine mapping for AppImage arch %s", appimageArch)
	}
}

// AssertDirELFArch recursively checks every regular ELF under dir for the
// requested machine. Symlinks are not followed.
func AssertDirELFArch(dir, appimageArch string) error {
	expected, err := elfMachineForAppImageArch(appimageArch)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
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
		if !info.Mode().IsRegular() {
			return nil
		}
		file, err := os.Open(path)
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
			return nil
		}
		if n < 20 || header[4] != 2 || header[5] != 1 {
			return &guard.GuardViolationError{
				Message:  fmt.Sprintf("Payload binary %s has an unsupported ELF header", path),
				Fragment: fmt.Sprintf("payload binary %s has an unsupported ELF header", path),
			}
		}
		machine := binary.LittleEndian.Uint16(header[18:20])
		if machine != expected {
			return &guard.GuardViolationError{
				Message:  fmt.Sprintf("Payload binary %s is not %s (ELF machine %d)", path, appimageArch, machine),
				Fragment: fmt.Sprintf("payload binary %s is not %s", path, appimageArch),
			}
		}
		return nil
	})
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
	switch payload := d.Payload.(type) {
	case *descriptor.DebTreePayload:
		tree := ""
		if payload != nil {
			tree = payload.Tree
		}
		source := filepath.Join(payloadRoot, tree)
		if info, err := os.Lstat(source); err != nil || !info.IsDir() {
			return fmt.Errorf("Missing payload tree: %s", source)
		}
		if err := copyDirContents(source, filepath.Join(ws.AppDir, "bin"), ws.AppDir); err != nil {
			return err
		}
		return AssertDirELFArch(ws.AppDir, ws.AppImageArch)
	case *descriptor.DebFilesPayload:
		if payload == nil {
			return fmt.Errorf("deb-files payload is missing")
		}
		for _, file := range payload.Files {
			source := filepath.Join(payloadRoot, file)
			if info, err := os.Lstat(source); err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("Missing payload file %s: %s", file, source)
			}
			if err := copyPath(source, filepath.Join(ws.AppDir, "bin", filepath.Base(file)), ws.AppDir); err != nil {
				return err
			}
		}
		for _, tree := range payload.Trees {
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
		return AssertDirELFArch(ws.AppDir, ws.AppImageArch)
	case *descriptor.AppImageTreePayload:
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
		return AssertDirELFArch(ws.AppDir, ws.AppImageArch)
	case *descriptor.TarballTreePayload:
		root, err := PayloadTarballRoot(d, payloadRoot)
		if err != nil {
			return err
		}
		sourceDir := filepath.Join(payloadRoot, root)
		if info, err := os.Lstat(sourceDir); err != nil || !info.IsDir() {
			return fmt.Errorf("Missing payload tree: %s", sourceDir)
		}
		target := "root"
		if payload != nil && payload.Target != "" {
			target = payload.Target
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
		return AssertDirELFArch(ws.AppDir, ws.AppImageArch)
	default:
		return fmt.Errorf("Unknown payload kind in descriptor: %s", descriptor.PayloadKind(d.Payload))
	}
}
