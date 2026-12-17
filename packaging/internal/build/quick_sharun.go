package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// QuickSharunEnv returns the descriptor's quick-sharun environment additions
// and the log notes for them.
func QuickSharunEnv(d *descriptor.AppImageDescriptor, getenv func(string) string) (map[string]string, []string) {
	if getenv == nil {
		getenv = os.Getenv
	}
	values := map[string]string{}
	notes := []string{}
	if d.QuickSharun.Hooks != nil && len(*d.QuickSharun.Hooks) > 0 {
		hooks := strings.Join(*d.QuickSharun.Hooks, ":")
		if existing := getenv("ADD_HOOKS"); existing != "" {
			hooks = existing + ":" + hooks
		}
		values["ADD_HOOKS"] = hooks
		notes = append(notes, "quick-sharun ADD_HOOKS="+hooks)
	}
	if d.QuickSharun.Env != nil {
		for _, key := range d.QuickSharun.Env.Keys() {
			value, _ := d.QuickSharun.Env.Get(key)
			values[key] = value
			notes = append(notes, fmt.Sprintf("quick-sharun %s=%s", key, value))
		}
	}
	return values, notes
}

// CollectTargets lists the payload and declared runtime quick-sharun targets.
func CollectTargets(d *descriptor.AppImageDescriptor, appDir string) ([]string, error) {
	targets := []string{}
	if d.Payload.Kind == "deb-files" && d.Payload.DebFiles != nil {
		for _, file := range d.Payload.DebFiles.Files {
			targets = append(targets, filepath.Join(appDir, "bin", filepath.Base(file)))
		}
	} else {
		entries, err := os.ReadDir(filepath.Join(appDir, "bin"))
		if err != nil {
			return nil, fmt.Errorf("No staged binaries in %s", filepath.Join(appDir, "bin"))
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			targets = append(targets, filepath.Join(appDir, "bin", entry.Name()))
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("No staged binaries in %s", filepath.Join(appDir, "bin"))
		}
		if d.Payload.Kind == "tarball-tree" {
			libexecEntries, err := os.ReadDir(filepath.Join(appDir, "libexec"))
			if err == nil {
				for _, entry := range libexecEntries {
					full := filepath.Join(appDir, "libexec", entry.Name())
					if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
						targets = append(targets, full)
					}
				}
			}
		}
	}
	if d.QuickSharun.Libraries != nil {
		for _, library := range *d.QuickSharun.Libraries {
			if _, err := os.Stat(library); err != nil {
				return nil, fmt.Errorf("Missing quick-sharun library: %s", library)
			}
			targets = append(targets, library)
		}
	}
	if d.QuickSharun.Targets != nil {
		for _, target := range *d.QuickSharun.Targets {
			if target == "" {
				continue
			}
			full := filepath.Join(appDir, target)
			if _, err := os.Stat(full); err != nil {
				return nil, fmt.Errorf("Missing quick-sharun target: %s", full)
			}
			targets = append(targets, full)
		}
	}
	return targets, nil
}

// NormalizePackagePayloadPermissions sets directory and file modes in an AppDir.
func NormalizePackagePayloadPermissions(root string) error {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("Missing package root: %s", root)
	}
	return filepath.WalkDir(root, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return os.Chmod(current, 0o755)
		case info.Mode().IsRegular():
			if info.Mode().Perm()&0o111 != 0 {
				return os.Chmod(current, 0o755)
			}
			return os.Chmod(current, 0o644)
		default:
			return nil
		}
	})
}

var missingLibraryPattern = regexp.MustCompile("[^[:space:]]+ => not found")

// ClassifyQuickSharunFailure maps a quick-sharun log's missing libraries to a
// failure message. The bool reports whether the log is attributable.
func ClassifyQuickSharunFailure(logPath string) (string, bool) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return "", false
	}
	text := string(data)
	if !strings.Contains(text, "is missing libraries") {
		return "", false
	}
	matches := missingLibraryPattern.FindAllString(text, -1)
	seen := map[string]bool{}
	names := []string{}
	for _, match := range matches {
		fields := strings.Fields(match)
		if len(fields) == 0 || seen[fields[0]] {
			continue
		}
		seen[fields[0]] = true
		names = append(names, fields[0])
	}
	sort.Strings(names)
	message := "payload libraries missing from the build environment"
	if len(names) > 0 {
		message += ": " + strings.Join(names, " ")
	}
	return message, true
}

// LogNeutralizeReport prints the neutralize command's INFO/WARN lines.
func LogNeutralizeReport(d *descriptor.AppImageDescriptor, appDir string, report NeutralizeReport, stderr io.Writer) {
	if stderr == nil {
		return
	}
	for _, file := range report.PatchedFiles {
		fmt.Fprintf(stderr, "[INFO] patched %s\n", file)
	}
	for _, file := range report.RemovedFeedFiles {
		fmt.Fprintf(stderr, "[INFO] removed update feed %s\n", file)
	}
	if len(report.RemovedJSONKeys) > 0 {
		fmt.Fprintf(stderr, "[INFO] removed %s\n", strings.Join(report.RemovedJSONKeys, ", "))
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(stderr, "[WARN] %s\n", warning)
	}
	if d.Updater.ResidualScan != nil && len(report.Survivors) == 0 {
		fmt.Fprintf(stderr, "[INFO] verified no residual updater endpoints in %s\n", appDir)
	}
}
