package build

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

// WaylandHookName is the AppRun hook the tap installs.
const WaylandHookName = "00-wayland-only.hook"

var (
	elfMagic              = []byte{0x7f, 0x45, 0x4c, 0x46}
	patchSkipDirs         = map[string]bool{"node_modules": true, ".git": true}
	waylandBackendExports = map[string][]string{
		"auto":     {},
		"gdk":      {"export GDK_BACKEND=wayland"},
		"electron": {"export XDG_SESSION_TYPE=wayland", "export ELECTRON_OZONE_PLATFORM_HINT=wayland"},
		"moz":      {"export GDK_BACKEND=wayland", "export MOZ_ENABLE_WAYLAND=1"},
	}
)

// Survivor is one residual updater endpoint occurrence.
type Survivor struct {
	File    string
	Pattern string
}

type scanNeedle struct {
	pattern string
	bytes   []byte
}

// NeutralizeReport records what neutralization changed and found.
type NeutralizeReport struct {
	PatchedFiles     []string
	RemovedFeedFiles []string
	RemovedJSONKeys  []string
	Survivors        []Survivor
	Warnings         []string
}

func walkFiles(root string, skipDirs map[string]bool) ([]string, error) {
	files := []string{}
	var visit func(dir string) error
	visit = func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				if skipDirs[entry.Name()] {
					continue
				}
				if err := visit(full); err != nil {
					return err
				}
				continue
			}
			if entry.Type().IsRegular() {
				files = append(files, full)
			}
		}
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	return files, nil
}

// IsELF reports whether bytes start with the ELF magic.
func IsELF(data []byte) bool {
	return len(data) >= len(elfMagic) && bytes.Equal(data[:len(elfMagic)], elfMagic)
}

func isTextContent(data []byte) bool {
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

func replaceAllBytes(data, from, to []byte, sameLength bool) ([]byte, error) {
	if sameLength && len(from) != len(to) {
		return nil, fmt.Errorf("refusing to patch with a different-length replacement: %d vs %d", len(from), len(to))
	}
	if len(from) == 0 {
		return data, nil
	}
	var out bytes.Buffer
	last := 0
	for {
		index := bytes.Index(data[last:], from)
		if index < 0 {
			break
		}
		index += last
		out.Write(data[last:index])
		out.Write(to)
		last = index + len(from)
	}
	if last == 0 {
		return data, nil
	}
	out.Write(data[last:])
	return out.Bytes(), nil
}

func patchEndpoint(appDirPath string, patch *descriptor.EndpointPatch, report *NeutralizeReport) error {
	from := []byte(patch.From)
	textTo := []byte(patch.TextReplacement)
	binaryTo := []byte(patch.BinaryReplacement)
	if err := guard.SameLength(patch.From, patch.BinaryReplacement, "endpoint"); err != nil {
		return err
	}
	var targets []string
	if patch.Targets.All {
		files, err := walkFiles(appDirPath, patchSkipDirs)
		if err != nil {
			return err
		}
		targets = files
	} else {
		for _, relative := range patch.Targets.Paths {
			targets = append(targets, filepath.Join(appDirPath, relative))
		}
	}
	for _, file := range targets {
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			if !patch.Targets.All {
				return fmt.Errorf("endpoint patch target does not exist: %s", file)
			}
			continue
		}
		original, err := readFileInside(appDirPath, file, "endpoint patch target")
		if err != nil {
			return err
		}
		if !bytes.Contains(original, from) {
			continue
		}
		binary := IsELF(original) || !isTextContent(original)
		to := textTo
		if binary {
			to = binaryTo
		}
		updated, err := replaceAllBytes(original, from, to, binary)
		if err != nil {
			return err
		}
		if binary && len(updated) != len(original) {
			return fmt.Errorf("binary patch changed the size of %s: %d -> %d", file, len(original), len(updated))
		}
		if err := writeFileInside(appDirPath, file, updated, info.Mode().Perm()); err != nil {
			return err
		}
		report.PatchedFiles = append(report.PatchedFiles, file)
	}
	return nil
}

func removeJSONKeys(appDirPath, file string, keys []string, report *NeutralizeReport) error {
	full, err := resolveInside(appDirPath, filepath.Join(appDirPath, file), "JSON updater file", true)
	if err != nil {
		return err
	}
	info, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s not found; no JSON updater keys removed", file))
			return nil
		}
		return err
	}
	data, err := readFileInside(appDirPath, full, "JSON updater file")
	if err != nil {
		return err
	}
	parsedValue, err := orderedjson.ParseOrderedJSON(data)
	if err != nil {
		return err
	}
	parsed, ok := parsedValue.(*orderedjson.OrderedMap)
	if !ok {
		return fmt.Errorf("%s is not a JSON object", file)
	}
	removed := []string{}
	for _, key := range keys {
		if parsed.Has(key) {
			parsed.Delete(key)
			removed = append(removed, key)
		}
	}
	if len(removed) > 0 {
		encoded, err := orderedjson.EncodeOrderedJSON(parsed, "\t")
		if err != nil {
			return err
		}
		encoded = append(encoded, '\n')
		if err := writeFileInside(appDirPath, full, encoded, info.Mode().Perm()); err != nil {
			return err
		}
		report.RemovedJSONKeys = append(report.RemovedJSONKeys, removed...)
	}
	remaining := []string{}
	for _, key := range keys {
		if parsed.Has(key) {
			remaining = append(remaining, key)
		}
	}
	if len(remaining) > 0 {
		return fmt.Errorf("%s still declares %s", file, strings.Join(remaining, ", "))
	}
	return nil
}

func removeFeeds(appDirPath string, paths []string, required bool, report *NeutralizeReport) error {
	for _, relative := range paths {
		full, err := resolveInside(appDirPath, filepath.Join(appDirPath, relative), "update feed", true)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(full); err != nil {
			if os.IsNotExist(err) {
				if required {
					return &guard.GuardViolationError{
						Message: fmt.Sprintf("expected upstream update feed is missing: %s", full),
					}
				}
				continue
			}
			return err
		}
		if err := os.Remove(full); err != nil {
			return err
		}
		report.RemovedFeedFiles = append(report.RemovedFeedFiles, full)
	}
	return nil
}

func scanForSurvivors(appDirPath string, patterns []string, report *NeutralizeReport) error {
	needles := make([]scanNeedle, 0, len(patterns))
	for _, pattern := range patterns {
		needles = append(needles, scanNeedle{pattern: pattern, bytes: []byte(pattern)})
	}
	files, err := walkFiles(appDirPath, map[string]bool{})
	if err != nil {
		return err
	}
	for _, file := range files {
		found, err := scanFileForNeedles(file, needles)
		if err != nil {
			return fmt.Errorf("scanning %s: %w", file, err)
		}
		for _, pattern := range found {
			report.Survivors = append(report.Survivors, Survivor{File: file, Pattern: pattern})
		}
	}
	return nil
}

func scanFileForNeedles(file string, needles []scanNeedle) ([]string, error) {
	handle, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	maxLen := 0
	for _, item := range needles {
		if len(item.bytes) > maxLen {
			maxLen = len(item.bytes)
		}
	}
	matched := make([]bool, len(needles))
	found := []string{}
	overlap := []byte{}
	buffer := make([]byte, 64*1024)
	for {
		n, readErr := handle.Read(buffer)
		if n > 0 {
			data := make([]byte, len(overlap)+n)
			copy(data, overlap)
			copy(data[len(overlap):], buffer[:n])
			for index, item := range needles {
				if matched[index] {
					continue
				}
				if bytes.Contains(data, item.bytes) {
					matched[index] = true
					found = append(found, item.pattern)
				}
			}
			all := true
			for _, seen := range matched {
				if !seen {
					all = false
					break
				}
			}
			if all {
				return found, nil
			}
			if maxLen > 1 {
				tail := len(data) - (maxLen - 1)
				if tail < 0 {
					tail = 0
				}
				overlap = append(overlap[:0], data[tail:]...)
			} else {
				overlap = overlap[:0]
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				return found, nil
			}
			return nil, readErr
		}
	}
}

// NeutralizeUpdater applies the descriptor's updater neutralization and scan.
func NeutralizeUpdater(d *descriptor.AppImageDescriptor, appDirPath string) (NeutralizeReport, error) {
	report := NeutralizeReport{
		PatchedFiles:     []string{},
		RemovedFeedFiles: []string{},
		RemovedJSONKeys:  []string{},
		Survivors:        []Survivor{},
		Warnings:         []string{},
	}
	updater := d.Updater
	if updater.RemoveJSONKeys != nil {
		if err := removeJSONKeys(appDirPath, updater.RemoveJSONKeys.File, updater.RemoveJSONKeys.Keys, &report); err != nil {
			return report, err
		}
	}
	if updater.RemoveFeed != nil {
		if err := removeFeeds(appDirPath, updater.RemoveFeed.Paths, updater.RemoveFeed.Required, &report); err != nil {
			return report, err
		}
	}
	if updater.PatchEndpoint != nil {
		if err := patchEndpoint(appDirPath, updater.PatchEndpoint, &report); err != nil {
			return report, err
		}
	}
	if updater.ResidualScan != nil {
		if err := scanForSurvivors(appDirPath, updater.ResidualScan.Patterns, &report); err != nil {
			return report, err
		}
		if len(report.Survivors) > 0 {
			parts := make([]string, 0, len(report.Survivors))
			for _, entry := range report.Survivors {
				parts = append(parts, fmt.Sprintf("%s (%s)", entry.File, entry.Pattern))
			}
			detail := strings.Join(parts, ", ")
			if updater.ResidualScan.Severity == "error" {
				return report, &UpdaterResidualError{Message: "updater neutralization incomplete: " + detail}
			}
			report.Warnings = append(report.Warnings, "updater neutralization incomplete: "+detail)
		}
	}
	return report, nil
}

func copyFile(source, destination, root string, mode os.FileMode) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return writeFileInside(root, destination, data, mode)
}

// FinalizeApp writes .env, runtime hooks and extra files into the AppDir.
func FinalizeApp(d *descriptor.AppImageDescriptor, appDirPath, appsDir, waylandHookSource string) ([]string, error) {
	return finalizeApp(d, appDirPath, appsDir, waylandHookSource, nil)
}

func finalizeApp(d *descriptor.AppImageDescriptor, appDirPath, appsDir, waylandHookSource string, waylandHookContent []byte) ([]string, error) {
	notes := []string{}
	updater := d.Updater

	if updater.Env != nil {
		envPath := filepath.Join(appDirPath, ".env")
		existing := ""
		if data, err := readFileInside(appDirPath, envPath, ".env"); err == nil {
			existing = string(data)
		} else if _, statErr := os.Lstat(envPath); statErr != nil && os.IsNotExist(statErr) {
			// no existing .env
		} else {
			return notes, err
		}
		lines := []string{}
		if existing != "" {
			for _, line := range strings.Split(existing, "\n") {
				if line != "" {
					lines = append(lines, line)
				}
			}
		}
		keys := updater.Env.Keys()
		for _, key := range keys {
			value, _ := updater.Env.Get(key)
			single, err := guard.SingleLine(value, "env "+key)
			if err != nil {
				return notes, err
			}
			line := key + "=" + single
			found := false
			for _, existingLine := range lines {
				if existingLine == line {
					found = true
					break
				}
			}
			if !found {
				lines = append(lines, line)
			}
		}
		if err := writeFileInside(appDirPath, envPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return notes, err
		}
		notes = append(notes, fmt.Sprintf("wrote %s to %s", strings.Join(keys, ", "), envPath))
	}

	if updater.Hook != "" {
		source := filepath.Join(appsDir, d.ID, updater.Hook)
		if _, err := os.Stat(source); err != nil {
			return notes, fmt.Errorf("Missing runtime hook: %s", source)
		}
		binDir := filepath.Join(appDirPath, "bin")
		if info, err := os.Lstat(binDir); err != nil || !info.IsDir() {
			return notes, fmt.Errorf("Missing AppDir bin directory: %s", binDir)
		}
		destination := filepath.Join(binDir, filepath.Base(source))
		if err := copyFile(source, destination, appDirPath, 0o755); err != nil {
			return notes, err
		}
		notes = append(notes, fmt.Sprintf("installed runtime hook %s", destination))
	}

	if d.WaylandOnly {
		binDir := filepath.Join(appDirPath, "bin")
		if info, err := os.Lstat(binDir); err != nil || !info.IsDir() {
			return notes, fmt.Errorf("Missing AppDir bin directory: %s", binDir)
		}
		var guard []byte
		if waylandHookContent != nil {
			guard = waylandHookContent
		} else {
			if _, err := os.Stat(waylandHookSource); err != nil {
				return notes, fmt.Errorf("Missing Wayland-only hook: %s", waylandHookSource)
			}
			var err error
			guard, err = os.ReadFile(waylandHookSource)
			if err != nil {
				return notes, err
			}
		}
		exports := waylandBackendExports[d.WaylandBackend]
		content := string(guard)
		if len(exports) > 0 {
			content = content + "\n" + strings.Join(exports, "\n") + "\n"
		}
		destination := filepath.Join(binDir, WaylandHookName)
		if err := writeFileInside(appDirPath, destination, []byte(content), 0o755); err != nil {
			return notes, err
		}
		notes = append(notes, fmt.Sprintf("installed Wayland-only hook %s", destination))
	}

	for _, file := range d.ExtraFiles {
		source := filepath.Join(appsDir, d.ID, file.Source)
		info, err := os.Stat(source)
		if err != nil || !info.Mode().IsRegular() {
			return notes, fmt.Errorf("Missing extra file: %s", source)
		}
		destination := filepath.Join(appDirPath, file.Target)
		if _, err := resolveInside(appDirPath, destination, "extra file", true); err != nil {
			return notes, err
		}
		existing, readErr := os.ReadFile(destination)
		if readErr == nil {
			sourceData, err := os.ReadFile(source)
			if err != nil {
				return notes, err
			}
			if !bytes.Equal(sourceData, existing) {
				return notes, fmt.Errorf("Refusing to overwrite existing file: %s", destination)
			}
		} else if os.IsNotExist(readErr) {
			if err := copyFile(source, destination, appDirPath, 0o644); err != nil {
				return notes, err
			}
		} else {
			return notes, readErr
		}
		if err := os.Chmod(destination, 0o644); err != nil {
			return notes, err
		}
		notes = append(notes, fmt.Sprintf("installed extra file %s", file.Target))
	}
	return notes, nil
}
