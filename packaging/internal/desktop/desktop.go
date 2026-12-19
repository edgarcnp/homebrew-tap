package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// Result is what Check found in the applications directory.
type Result struct {
	Expected string
	Found    []string
}

// MissingApplicationsDirError reports that applicationsDir does not exist.
type MissingApplicationsDirError struct{ Path string }

func (e *MissingApplicationsDirError) Error() string {
	return fmt.Sprintf("no applications directory at %s", e.Path)
}

// Check scans applicationsDir for desktop entries belonging to d.
func Check(d *descriptor.AppImageDescriptor, applicationsDir string) (Result, error) {
	expected := cask.LauncherID(d) + ".desktop"
	if d.CaskDesktopEntry != nil && d.CaskDesktopEntry.From != "" {
		from := d.CaskDesktopEntry.From
		if index := strings.LastIndex(from, "/"); index >= 0 {
			from = from[index+1:]
		}
		expected = from
	}
	info, err := os.Stat(applicationsDir)
	if err != nil || !info.IsDir() {
		return Result{}, &MissingApplicationsDirError{Path: applicationsDir}
	}
	entries, err := os.ReadDir(applicationsDir)
	if err != nil {
		return Result{}, err
	}
	found := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".desktop") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(applicationsDir, entry.Name()))
		if err != nil {
			return Result{}, err
		}
		execLine, ok := firstExecLine(string(data))
		if !ok {
			continue
		}
		if belongsTo(d, execLine) {
			found = append(found, entry.Name())
		}
	}
	sort.Strings(found)
	return Result{Expected: expected, Found: found}, nil
}

func firstExecLine(content string) (string, bool) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "Exec=") {
			return line, true
		}
	}
	return "", false
}

func containsBinary(execLine, binary string) bool {
	needle := "/bin/" + binary
	for offset := 0; offset < len(execLine); {
		index := strings.Index(execLine[offset:], needle)
		if index < 0 {
			return false
		}
		end := offset + index + len(needle)
		if end == len(execLine) || strings.ContainsRune(" \t\"'\r", rune(execLine[end])) {
			return true
		}
		offset = end
	}
	return false
}

func execCommand(execLine string) string {
	fields := strings.Fields(strings.TrimPrefix(execLine, "Exec="))
	index := 0
	if len(fields) > 0 && fields[0] == "env" {
		index = 1
		for index < len(fields) && strings.Contains(fields[index], "=") {
			index++
		}
	}
	if index >= len(fields) {
		return ""
	}
	return strings.Trim(fields[index], "\"'")
}

func belongsTo(d *descriptor.AppImageDescriptor, execLine string) bool {
	command := execCommand(execLine)
	if command == "" {
		return false
	}
	for _, binary := range d.BinaryTargets {
		if containsBinary("Exec="+command, binary) {
			return true
		}
	}
	return strings.Contains(command, "/"+d.AssetPrefix+"-") && strings.HasSuffix(command, ".AppImage")
}
