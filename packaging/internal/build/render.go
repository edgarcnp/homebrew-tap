package build

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/fsutil"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

var (
	desktopTokenPattern   = regexp.MustCompile("__[A-Z_]+__")
	desktopVersionPattern = regexp.MustCompile("^[0-9A-Za-z._+-]+$")
	requiredDesktopKeys   = []string{"Name=", "Comment=", "Exec=", "Icon=", "Type=Application"}
)

// LauncherID is the desktop entry name: desktopId when set, else the cask.
func LauncherID(d *descriptor.AppImageDescriptor) string {
	if d.DesktopID != "" {
		return d.DesktopID
	}
	return d.Cask
}

// RenderDesktopEntry substitutes the descriptor template in one pass.
func RenderDesktopEntry(d *descriptor.AppImageDescriptor, version, appsDir string) (string, error) {
	templatePath := filepath.Join(appsDir, d.ID, d.DesktopTemplate)
	if _, err := os.Stat(templatePath); err != nil {
		return "", fmt.Errorf("Missing desktop template: %s", templatePath)
	}
	template, err := os.ReadFile(templatePath)
	if err != nil {
		return "", err
	}
	displayName, err := guard.SingleLine(d.DisplayName, "displayName")
	if err != nil {
		return "", err
	}
	comment, err := guard.SingleLine(d.Comment, "comment")
	if err != nil {
		return "", err
	}
	versionSafe, err := guard.SingleLine(version, "version")
	if err != nil {
		return "", err
	}
	if !desktopVersionPattern.MatchString(versionSafe) {
		return "", fmt.Errorf("Unsafe desktop entry version: %s", version)
	}
	substitutions := map[string]string{
		"__PACKAGE_NAME__":         d.Cask,
		"__PACKAGE_DISPLAY_NAME__": displayName,
		"__PACKAGE_COMMENT__":      comment,
		"__VERSION__":              versionSafe,
	}
	rendered := desktopTokenPattern.ReplaceAllStringFunc(string(template), func(token string) string {
		if value, ok := substitutions[token]; ok {
			return value
		}
		return token
	})
	if leftover := desktopTokenPattern.FindString(rendered); leftover != "" {
		return "", fmt.Errorf("Desktop template has an unsubstituted token: %s", leftover)
	}
	if !strings.HasSuffix(rendered, "\n") {
		rendered += "\n"
	}
	for _, key := range requiredDesktopKeys {
		if !strings.Contains(rendered, "\n"+key) {
			return "", fmt.Errorf("Desktop template is missing a %s entry", key)
		}
	}
	return rendered, nil
}

// WriteDesktopEntry renders and atomically writes a 0644 desktop entry.
func WriteDesktopEntry(d *descriptor.AppImageDescriptor, version, appsDir, destination string) error {
	rendered, err := RenderDesktopEntry(d, version, appsDir)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(destination, []byte(rendered), 0o644); err != nil {
		return err
	}
	return os.Chmod(destination, 0o644)
}
