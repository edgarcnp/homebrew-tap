package build

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func desktopEntryNames(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	names := []string{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".desktop") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

// AssertPackagedDesktop verifies the AppImage root carries only the launcher entry.
func AssertPackagedDesktop(ctx context.Context, runner *Runner, appImage, launcherName string) error {
	if runner == nil {
		runner = &Runner{}
	}
	expected := launcherName + ".desktop"
	extractDir, err := os.MkdirTemp("", "tapbuild-desktop.")
	if err != nil {
		return fmt.Errorf("mktemp failed for the desktop entry check: %w", err)
	}
	defer os.RemoveAll(extractDir)
	if err := runner.Run(ctx, CommandSpec{
		Name:   appImage,
		Args:   []string{"--appimage-extract", "*.desktop"},
		Dir:    extractDir,
		Stdout: io.Discard,
		Stderr: io.Discard,
	}); err != nil {
		return fmt.Errorf("Desktop entry check: --appimage-extract failed for %s", appImage)
	}
	root := filepath.Join(extractDir, "squashfs-root")
	names := desktopEntryNames(root)
	display := strings.Join(names, "\n")
	if display == "" {
		display = "no desktop entry"
	}
	if display != expected {
		message := fmt.Sprintf("the packaged AppImage ships '%s' at its root; expected only %s, because Homebrew's app_image artifact installs the root entry beside the cask's own", display, expected)
		return &guard.GuardViolationError{Message: message, Fragment: message}
	}
	info, err := os.Lstat(filepath.Join(root, expected))
	if err != nil || !info.Mode().IsRegular() {
		message := fmt.Sprintf("the packaged AppImage ships %s as a non-regular file; expected a regular desktop entry", expected)
		return &guard.GuardViolationError{Message: message, Fragment: message}
	}
	return nil
}
