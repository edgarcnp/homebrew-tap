package artifact

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
)

// MaxYAMLBytes caps the electron-builder update yml.
const MaxYAMLBytes = 64 * 1024

var (
	updateYMLTop       = regexp.MustCompile("^(version|path|sha512):\\s*(.*)\\s*$")
	updateYMLFileEntry = regexp.MustCompile("^ {2}- url:\\s*(\\S+)\\s*$")
	updateYMLFileField = regexp.MustCompile("^ {4}(sha512|size|blockMapSize):\\s*(\\S+)\\s*$")
	updateYMLSHA512    = regexp.MustCompile("^[A-Za-z0-9+/]{86}==$")
	updateYMLLineBreak = regexp.MustCompile("\\r?\\n")
)

// UpdateYML is the verified update feed entry.
type UpdateYML struct {
	SHA512 string
	Size   int64
}

func updateYMLConflict(message string) error {
	return &UpstreamConflictError{
		Message:  message,
		Evidence: map[string]string{"reason": "update_yml_invalid"},
	}
}

// ParseUpdateYML parses the electron-builder update yml and cross-checks it.
func ParseUpdateYML(body, expectedVersion, expectedAsset string) (UpdateYML, error) {
	if len(body) > MaxYAMLBytes {
		return UpdateYML{}, updateYMLConflict("update yml too large")
	}
	top := map[string]string{}
	files := []map[string]string{}
	inFiles := false
	for _, line := range updateYMLLineBreak.Split(body, -1) {
		if strings.HasPrefix(line, "files:") {
			inFiles = true
			continue
		}
		if match := updateYMLTop.FindStringSubmatch(line); match != nil {
			inFiles = false
			key, value := match[1], match[2]
			if _, exists := top[key]; !exists {
				top[key] = value
			}
			continue
		}
		if !inFiles {
			continue
		}
		if match := updateYMLFileEntry.FindStringSubmatch(line); match != nil {
			files = append(files, map[string]string{"url": match[1]})
			continue
		}
		if match := updateYMLFileField.FindStringSubmatch(line); match != nil && len(files) > 0 {
			files[len(files)-1][match[1]] = match[2]
		}
	}
	for _, key := range []string{"version", "path", "sha512"} {
		if _, present := top[key]; !present {
			return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml missing %s", key))
		}
	}
	if len(files) == 0 {
		return UpdateYML{}, updateYMLConflict("update yml has no files entries")
	}
	var first map[string]string
	for _, entry := range files {
		if entry["url"] != expectedAsset {
			continue
		}
		if first != nil {
			return UpdateYML{}, updateYMLConflict("update yml has duplicate files entries for " + expectedAsset)
		}
		first = entry
	}
	if first == nil {
		return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml asset %s/%s does not match expected %s", top["path"], files[0]["url"], expectedAsset))
	}
	for _, key := range []string{"sha512", "size"} {
		if _, present := first[key]; !present {
			return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml files entry missing %s", key))
		}
	}
	if top["version"] != expectedVersion {
		return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml version %s does not match tag version %s", top["version"], expectedVersion))
	}
	if top["path"] != expectedAsset {
		return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml asset %s/%s does not match expected %s", top["path"], first["url"], expectedAsset))
	}
	if top["sha512"] != first["sha512"] {
		return UpdateYML{}, updateYMLConflict("update yml top-level sha512 disagrees with the files entry")
	}
	sha512 := first["sha512"]
	if !updateYMLSHA512.MatchString(sha512) {
		snippet := sha512
		if len(snippet) > 16 {
			snippet = snippet[:16]
		}
		return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml sha512 is not a base64 SHA-512: %s...", snippet))
	}
	sizeValue, err := strconv.ParseFloat(first["size"], 64)
	if err != nil || math.IsNaN(sizeValue) || math.IsInf(sizeValue, 0) || math.Trunc(sizeValue) != sizeValue || sizeValue <= 0 || sizeValue > float64(guard.MaxPayloadBytes) || sizeValue > float64(jscompat.MaxSafeInteger) {
		return UpdateYML{}, updateYMLConflict(fmt.Sprintf("update yml size is not a sane byte count: %s", first["size"]))
	}
	return UpdateYML{SHA512: sha512, Size: int64(sizeValue)}, nil
}
