package release

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/debversion"
)

// UpstreamRecord is one architecture's upstream artifact pin.
type UpstreamRecord struct {
	SHA256 string
	URL    string
}

// RenderReleaseNotes renders the release body: checksum table plus sources.
func RenderReleaseNotes(cask, assetPrefix string, upstreams map[arch.Architecture]UpstreamRecord, assetDir string) (string, error) {
	upstreamSHA := func(architecture arch.Architecture) string {
		if record, ok := upstreams[architecture]; ok && record.SHA256 != "" {
			return record.SHA256
		}
		return "n/a"
	}
	var lines []string
	lines = append(lines, "## Artifact checksums", "")
	lines = append(lines,
		"Upstream package integrity is verified against the declared artifact (release digest, signed release tarball or update manifest SHA-256) before packaging; the AppImage hashes are enforced by the "+string(rune(96))+cask+string(rune(96))+" cask at install.",
		"",
	)
	lines = append(lines, "| Artifact | SHA-256 |", "| --- | --- |")
	lines = append(lines, fmt.Sprintf("| Upstream package (amd64) | %s%s%s |", string(rune(96)), upstreamSHA(arch.Amd64), string(rune(96))))
	if _, ok := upstreams[arch.Arm64]; ok {
		lines = append(lines, fmt.Sprintf("| Upstream package (arm64) | %s%s%s |", string(rune(96)), upstreamSHA(arch.Arm64), string(rune(96))))
	}
	assets, err := releasedAssets(assetDir, assetPrefix)
	if err != nil {
		return "", err
	}
	for _, file := range assets {
		data, err := os.ReadFile(filepath.Join(assetDir, file))
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		lines = append(lines, fmt.Sprintf("| AppImage (%s) | %s%s%s |", appimageArchOf(file), string(rune(96)), hex.EncodeToString(sum[:]), string(rune(96))))
	}
	lines = append(lines, "", "### Sources")
	amd64URL := ""
	if record, ok := upstreams[arch.Amd64]; ok {
		amd64URL = record.URL
	}
	lines = append(lines, "- Upstream package (amd64): "+amd64URL)
	if record, ok := upstreams[arch.Arm64]; ok {
		lines = append(lines, "- Upstream package (arm64): "+record.URL)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// PrunePlan is the versions found and the stale ones to delete.
type PrunePlan struct {
	Versions []string
	Stale    []string
}

// PlanReleasePrune selects releases beyond the keep window by dpkg order.
func PlanReleasePrune(tags []string, prefix string, keep int) (PrunePlan, error) {
	if keep < 0 {
		return PrunePlan{}, fmt.Errorf("keep must be a non-negative integer, got %d", keep)
	}
	if prefix == "" {
		return PrunePlan{}, fmt.Errorf("release prefix must not be empty")
	}
	versions := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag == "" || !strings.HasPrefix(tag, prefix) {
			continue
		}
		version := tag[len(prefix):]
		if version == "" {
			return PrunePlan{}, fmt.Errorf("release tag %s has an empty version", tag)
		}
		versions = append(versions, version)
	}
	sorted, err := debversion.SortDebVersions(versions)
	if err != nil {
		return PrunePlan{}, err
	}
	if sorted == nil {
		sorted = []string{}
	}
	count := len(sorted) - keep
	if count < 0 {
		count = 0
	}
	stale := make([]string, count)
	copy(stale, sorted[:count])
	return PrunePlan{Versions: sorted, Stale: stale}, nil
}

// PlanReleaseCleanup returns tags outside every current tag prefix.
func PlanReleaseCleanup(tags, prefixes []string) ([]string, error) {
	if len(prefixes) == 0 {
		return nil, fmt.Errorf("release-cleanup needs at least one current tag prefix")
	}
	current := make([]string, 0, len(prefixes))
	seenPrefix := map[string]bool{}
	for _, prefix := range prefixes {
		if prefix == "" {
			return nil, fmt.Errorf("release-cleanup prefix must not be empty")
		}
		if !seenPrefix[prefix] {
			seenPrefix[prefix] = true
			current = append(current, prefix)
		}
	}
	seenTag := map[string]bool{}
	stale := make([]string, 0)
	for _, tag := range tags {
		if tag == "" || seenTag[tag] {
			continue
		}
		seenTag[tag] = true
		covered := false
		for _, prefix := range current {
			if strings.HasPrefix(tag, prefix) {
				covered = true
				break
			}
		}
		if !covered {
			stale = append(stale, tag)
		}
	}
	sort.Strings(stale)
	return stale, nil
}

func releasedAssets(assetDir, assetPrefix string) ([]string, error) {
	entries, err := os.ReadDir(assetDir)
	if err != nil {
		return nil, err
	}
	assets := make([]string, 0)
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, assetPrefix+"-") && strings.HasSuffix(name, ".AppImage") {
			assets = append(assets, name)
		}
	}
	sort.Strings(assets)
	return assets, nil
}

func appimageArchOf(fileName string) string {
	base := strings.TrimSuffix(fileName, ".AppImage")
	index := strings.LastIndex(base, "-")
	return base[index+1:]
}
