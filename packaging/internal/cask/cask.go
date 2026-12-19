package cask

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

// State is the pin a cask carries. AppImage casks name their architectures;
// font casks carry one arch-independent digest.
type State struct {
	Kind       string
	Version    string
	SHA256     map[arch.Architecture]string
	FontSHA256 string
}

type stateArchHashesJSON struct {
	Arm64 *string `json:"arm64,omitempty"`
	Amd64 *string `json:"amd64,omitempty"`
}

type appImageStateJSON struct {
	Kind    string              `json:"kind"`
	Version string              `json:"version"`
	SHA256  stateArchHashesJSON `json:"sha256"`
}

type fontStateJSON struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// MarshalJSON renders the cask state as the CLI's read output, keeping the
// pinned arm64 hash before amd64.
func (s State) MarshalJSON() ([]byte, error) {
	if s.Kind == "font" {
		return json.Marshal(fontStateJSON{Kind: "font", Version: s.Version, SHA256: s.FontSHA256})
	}
	hashes := stateArchHashesJSON{}
	if value, ok := s.SHA256[arch.Arm64]; ok {
		hashes.Arm64 = &value
	}
	if value, ok := s.SHA256[arch.Amd64]; ok {
		hashes.Amd64 = &value
	}
	return json.Marshal(appImageStateJSON{Kind: "appimage", Version: s.Version, SHA256: hashes})
}

var (
	versionStanza = regexp.MustCompile("(?m)^[ \\t]*version \"([^\"]*)\"")
	urlStanza     = regexp.MustCompile("(?m)^  url \"([^\"]*)\"")
	arm64SHA256   = regexp.MustCompile("(?m)^[ \\t]*(?:sha256[ \\t]+)?arm64_linux:[ \\t]*\"([0-9a-f]{64})\"")
	x86SHA256     = regexp.MustCompile("(?m)^[ \\t]*(?:sha256[ \\t]+)?x86_64_linux:[ \\t]*\"([0-9a-f]{64})\"")
	singleSHA256  = regexp.MustCompile("(?m)^[ \\t]*sha256 \"([0-9a-f]{64})\"")
	dependsArch   = regexp.MustCompile("depends_on arch: :(x86_64|arm64)")

	versionUpdate = regexp.MustCompile("(?m)^([ \\t]*)version \"[^\"]*\"")
	singleUpdate  = regexp.MustCompile("(?m)^([ \\t]*sha256 \")[0-9a-f]{64}(\")")
	arm64Update   = regexp.MustCompile("(arm64_linux:[ \\t]*)\"[0-9a-f]{64}\"")
	x86Update     = regexp.MustCompile("(x86_64_linux:[ \\t]*)\"[0-9a-f]{64}\"")

	appImageStanza   = regexp.MustCompile("[ \\t]app_image \"")
	binaryStanza     = regexp.MustCompile("[ \\t]binary \"")
	fontStanza       = regexp.MustCompile("[ \\t]font \"")
	fontLine         = regexp.MustCompile(`(?m)^[ \t]*font "([^"]+)"[ \t]*$`)
	postflightStanza = regexp.MustCompile("(?m)^[ \\t]*postflight_steps\\b")
	skipsLivecheck   = regexp.MustCompile("livecheck do[ \\t]*\\n[ \\t]*skip ")
)

func failf(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}

func isDualArch(architectures []string) bool {
	if len(architectures) != 2 {
		return false
	}
	hasAmd64, hasArm64 := false, false
	for _, arch := range architectures {
		if arch == "amd64" {
			hasAmd64 = true
		}
		if arch == "arm64" {
			hasArm64 = true
		}
	}
	return hasAmd64 && hasArm64
}

func singleArch(architectures []string) (string, error) {
	if len(architectures) != 1 || architectures[0] == "" {
		return "", failf("expected a single architecture, got [%s]", strings.Join(architectures, ", "))
	}
	return architectures[0], nil
}

func iconExtension(d *descriptor.AppImageDescriptor) string {
	extension := path.Ext(d.Icon.Source)
	if extension == "" {
		return ".png"
	}
	return extension
}

func exactlyOne(source string, pattern *regexp.Regexp, label string) (string, error) {
	matches := pattern.FindAllStringSubmatch(source, -1)
	if len(matches) != 1 {
		return "", failf("cask must contain exactly one %s (found %d)", label, len(matches))
	}
	if len(matches[0]) < 2 {
		return "", failf("cask %s has no captured value", label)
	}
	return matches[0][1], nil
}

// ReadCask parses the version and checksum pin from cask source.
func ReadCask(source string) (State, error) {
	version, err := exactlyOne(source, versionStanza, "version stanza")
	if err != nil {
		return State{}, err
	}
	if version == "" {
		return State{}, failf("cask version is empty")
	}
	if _, err := guard.SingleLine(version, "cask version"); err != nil {
		return State{}, err
	}
	arm64Matches := arm64SHA256.FindAllStringSubmatch(source, -1)
	x86Matches := x86SHA256.FindAllStringSubmatch(source, -1)
	singleMatches := singleSHA256.FindAllStringSubmatch(source, -1)
	if len(arm64Matches) == 1 && len(x86Matches) == 1 && len(singleMatches) == 0 {
		arm64, err := exactlyOne(source, arm64SHA256, "arm64_linux sha256")
		if err != nil {
			return State{}, err
		}
		x86, err := exactlyOne(source, x86SHA256, "x86_64_linux sha256")
		if err != nil {
			return State{}, err
		}
		if _, err := guard.SHA256Hex(arm64, "arm64 sha256"); err != nil {
			return State{}, err
		}
		if _, err := guard.SHA256Hex(x86, "x86_64 sha256"); err != nil {
			return State{}, err
		}
		return State{
			Kind:    "appimage",
			Version: version,
			SHA256: map[arch.Architecture]string{
				arch.Arm64: arm64,
				arch.Amd64: x86,
			},
		}, nil
	}
	if len(arm64Matches) == 0 && len(x86Matches) == 0 && len(singleMatches) == 1 {
		hash, err := guard.SHA256Hex(singleMatches[0][1], "sha256")
		if err != nil {
			return State{}, err
		}
		archMatches := dependsArch.FindAllStringSubmatch(source, -1)
		if len(archMatches) == 0 {
			if !fontStanza.MatchString(source) {
				return State{}, failf("single-arch cask must contain exactly one depends_on arch (found 0)")
			}
			return State{Kind: "font", Version: version, FontSHA256: hash}, nil
		}
		if len(archMatches) != 1 {
			return State{}, failf("single-arch cask must contain exactly one depends_on arch (found %d)", len(archMatches))
		}
		architecture, err := arch.ResolveBrewArch(archMatches[0][1])
		if err != nil {
			return State{}, err
		}
		appimageArch := arch.AppImageArch[architecture]
		urlMatches := urlStanza.FindAllStringSubmatch(source, -1)
		if len(urlMatches) != 1 {
			return State{}, failf("single-arch cask must contain exactly one url stanza (found %d)", len(urlMatches))
		}
		if !strings.Contains(urlMatches[0][1], "-"+appimageArch+".AppImage") {
			return State{}, failf("single-arch cask URL does not contain -%s.AppImage", appimageArch)
		}
		return State{
			Kind:    "appimage",
			Version: version,
			SHA256:  map[arch.Architecture]string{architecture: hash},
		}, nil
	}
	return State{}, failf(
		"cask must pin either both arch checksums (arm64_linux + x86_64_linux) or one single sha256 (found arm64=%d, x86_64=%d, single=%d)",
		len(arm64Matches), len(x86Matches), len(singleMatches),
	)
}

// ReadCaskFile reads and parses a cask file.
func ReadCaskFile(caskFile string) (State, error) {
	data, err := os.ReadFile(caskFile)
	if err != nil {
		return State{}, err
	}
	return ReadCask(string(data))
}

func replaceOnce(source string, pattern *regexp.Regexp, label string, replacer func(groups []string) string) (string, error) {
	matches := pattern.FindAllStringSubmatchIndex(source, -1)
	if len(matches) != 1 {
		return "", failf("cask must contain exactly one %s to update", label)
	}
	match := matches[0]
	groups := make([]string, len(match)/2)
	for index := range groups {
		start, end := match[2*index], match[2*index+1]
		if start >= 0 && end >= 0 {
			groups[index] = source[start:end]
		}
	}
	return source[:match[0]] + replacer(groups) + source[match[1]:], nil
}

func assertVersionLine(version string) (string, error) {
	if version == "" || strings.ContainsAny(version, "\"\\\r\n") {
		return "", failf("Unsafe cask version: %s", version)
	}
	return version, nil
}

// UpdateCask rewrites the version and checksums in place.
func UpdateCask(source string, state State) (string, error) {
	if state.Kind != "font" && state.Kind != "appimage" {
		return "", failf("Unknown cask kind: %s", state.Kind)
	}
	version, err := assertVersionLine(state.Version)
	if err != nil {
		return "", err
	}
	arm64Count := len(arm64SHA256.FindAllStringSubmatch(source, -1))
	x86Count := len(x86SHA256.FindAllStringSubmatch(source, -1))
	singleCount := len(singleSHA256.FindAllStringSubmatch(source, -1))
	updated, err := replaceOnce(source, versionUpdate, "version stanza", func(groups []string) string {
		return groups[1] + "version \"" + version + "\""
	})
	if err != nil {
		return "", err
	}
	if state.Kind == "font" {
		if arm64Count != 0 || x86Count != 0 || singleCount != 1 {
			return "", failf(
				"font cask update requires exactly one sha256 and no per-arch checksum (found arm64=%d, x86_64=%d, single=%d)",
				arm64Count, x86Count, singleCount,
			)
		}
		normalized, err := guard.SHA256Hex(state.FontSHA256, "sha256")
		if err != nil {
			return "", err
		}
		return replaceOnce(updated, singleUpdate, "single sha256", func(groups []string) string {
			return groups[1] + normalized + groups[2]
		})
	}
	if arm64Count == 1 && x86Count == 1 && singleCount == 0 {
		arm64Hash, hasArm64 := state.SHA256[arch.Arm64]
		amd64Hash, hasAmd64 := state.SHA256[arch.Amd64]
		if !hasArm64 || !hasAmd64 {
			return "", failf("dual-arch cask update requires both arm64 and amd64 checksums")
		}
		arm64Normalized, err := guard.SHA256Hex(arm64Hash, "arm64 sha256")
		if err != nil {
			return "", err
		}
		x86Normalized, err := guard.SHA256Hex(amd64Hash, "x86_64 sha256")
		if err != nil {
			return "", err
		}
		updated, err = replaceOnce(updated, arm64Update, "arm64_linux sha256", func(groups []string) string {
			return groups[1] + "\"" + arm64Normalized + "\""
		})
		if err != nil {
			return "", err
		}
		return replaceOnce(updated, x86Update, "x86_64_linux sha256", func(groups []string) string {
			return groups[1] + "\"" + x86Normalized + "\""
		})
	}
	if arm64Count == 0 && x86Count == 0 && singleCount == 1 {
		archMatches := dependsArch.FindAllStringSubmatch(updated, -1)
		if len(archMatches) != 1 {
			return "", failf("single-arch cask must contain exactly one depends_on arch")
		}
		architecture, err := arch.ResolveBrewArch(archMatches[0][1])
		if err != nil {
			return "", err
		}
		hash, present := state.SHA256[architecture]
		if !present {
			return "", failf("single-arch cask update requires the %s checksum", architecture)
		}
		other := arch.Arm64
		if architecture == arch.Amd64 {
			other = arch.Arm64
		} else {
			other = arch.Amd64
		}
		if _, exists := state.SHA256[other]; exists {
			return "", failf("single-arch (%s) cask update must not carry the %s checksum", architecture, other)
		}
		normalized, err := guard.SHA256Hex(hash, string(architecture)+" sha256")
		if err != nil {
			return "", err
		}
		return replaceOnce(updated, singleUpdate, "single sha256", func(groups []string) string {
			return groups[1] + normalized + groups[2]
		})
	}
	return "", failf(
		"cask must pin either both arch checksums (arm64_linux + x86_64_linux) or one single sha256 (found arm64=%d, x86_64=%d, single=%d)",
		arm64Count, x86Count, singleCount,
	)
}

// WriteCask updates a cask file atomically, preserving repository readability.
func WriteCask(caskFile string, state State) error {
	data, err := os.ReadFile(caskFile)
	if err != nil {
		return err
	}
	updated, err := UpdateCask(string(data), state)
	if err != nil {
		return err
	}
	return atomicfile.Write(caskFile, []byte(updated), 0o644)
}

// ExpectedCaskURL is the download URL a cask points at.
func ExpectedCaskURL(d *descriptor.AppImageDescriptor) string {
	base := "https://github.com/" + d.SourceRepo + "/releases/download/" +
		d.TagPrefix + "#{version}/" + d.AssetPrefix + "-#{version}-"
	if isDualArch(d.Architectures) {
		return base + "#{arch}.AppImage"
	}
	architecture, err := singleArch(d.Architectures)
	if err != nil {
		return ""
	}
	return base + arch.AppImageArch[arch.Architecture(architecture)] + ".AppImage"
}

// ExpectedAppImageAsset is the app_image asset name a cask declares.
func ExpectedAppImageAsset(d *descriptor.AppImageDescriptor) string {
	if isDualArch(d.Architectures) {
		return d.AssetPrefix + "-#{version}-#{arch}.AppImage"
	}
	architecture, err := singleArch(d.Architectures)
	if err != nil {
		return ""
	}
	return d.AssetPrefix + "-#{version}-" + arch.AppImageArch[arch.Architecture(architecture)] + ".AppImage"
}

// ExpectedFontURL is the upstream download URL a font cask points at.
func ExpectedFontURL(d *descriptor.FontDescriptor) string {
	normalized := strings.TrimRight(d.Artifact.Repository, "/")
	base := strings.Replace(normalized, "https://api.github.com/repos/", "https://github.com/", 1) + "/releases/download"
	template := strings.ReplaceAll(d.Artifact.AssetNameTemplate, "{version}", "#{version}")
	return base + "/" + d.Artifact.TagPrefix + "#{version}/" + template
}

// LauncherID is the desktopId when set, else the cask token.
func LauncherID(d *descriptor.AppImageDescriptor) string {
	if d.DesktopID != "" {
		return d.DesktopID
	}
	return d.Cask
}

func checkFontCask(d *descriptor.FontDescriptor, source string) []string {
	problems := []string{}
	require := func(condition bool, message string) {
		if !condition {
			problems = append(problems, message)
		}
	}
	require(strings.Contains(source, "cask \""+d.Cask+"\" do"), "cask token does not match the file")
	versionMatches := versionStanza.FindAllStringSubmatch(source, -1)
	require(len(versionMatches) == 1, fmt.Sprintf("expected one version stanza, found %d", len(versionMatches)))
	single := singleSHA256.FindAllStringSubmatch(source, -1)
	require(len(single) == 1, fmt.Sprintf("expected one single sha256, found %d", len(single)))
	require(len(arm64SHA256.FindAllStringSubmatch(source, -1)) == 0, "arch-independent cask must not pin arm64_linux")
	require(len(x86SHA256.FindAllStringSubmatch(source, -1)) == 0, "arch-independent cask must not pin x86_64_linux")
	require(len(dependsArch.FindAllStringSubmatch(source, -1)) == 0, "arch-independent cask must not depend on an arch")
	expectedURL := ExpectedFontURL(d)
	require(strings.Contains(source, "url \""+expectedURL+"\""), "url does not match "+expectedURL)
	require(strings.Contains(source, "name \""+d.AppName+"\""), fmt.Sprintf("cask name does not match appName \"%s\"", d.AppName))
	require(strings.Contains(source, "homepage \""+d.Homepage+"\""), fmt.Sprintf("homepage does not match \"%s\"", d.Homepage))
	expectedFonts := map[string]bool{}
	for _, file := range d.Payload.Files {
		expectedFonts[file] = true
	}
	seenFonts := map[string]bool{}
	for _, match := range fontLine.FindAllStringSubmatch(source, -1) {
		name := match[1]
		if !expectedFonts[name] {
			problems = append(problems, fmt.Sprintf("unexpected font stanza \"%s\"", name))
			continue
		}
		if seenFonts[name] {
			problems = append(problems, fmt.Sprintf("duplicate font stanza \"%s\"", name))
			continue
		}
		seenFonts[name] = true
	}
	for _, file := range d.Payload.Files {
		require(seenFonts[file], fmt.Sprintf("missing font stanza \"%s\"", file))
	}
	require(!appImageStanza.MatchString(source), "font cask must not install an AppImage")
	require(!binaryStanza.MatchString(source), "font cask must not expose a PATH binary")
	require(!postflightStanza.MatchString(source), "font cask must not run postflight_steps")
	require(strings.Contains(source, "depends_on :linux"), "missing depends_on :linux")
	skips := skipsLivecheck.MatchString(source)
	if d.Channel == "prerelease" {
		require(strings.Contains(source, "caveats"), "prerelease cask must explain the pin in a caveats block")
		require(skips, "prerelease cask must skip livecheck")
	} else {
		require(!strings.Contains(source, "caveats"), "stable cask must not carry the prerelease caveats")
		require(!skips, "stable cask must not skip livecheck")
		require(strings.Contains(source, "livecheck do"), "missing livecheck for the stable channel")
	}
	return problems
}

func desktopEntryLines(text string) []string {
	lines := []string{}
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines = append(lines, trimmed)
	}
	return lines
}

func expectedCaskDesktopEntryLines(d *descriptor.AppImageDescriptor) []string {
	template := d.DesktopTemplateText()
	if template == "" {
		return nil
	}
	rendered := strings.NewReplacer(
		"__PACKAGE_NAME__", d.Cask,
		"__PACKAGE_DISPLAY_NAME__", d.DisplayName,
		"__PACKAGE_COMMENT__", d.Comment,
		"__VERSION__", "#{version}",
	).Replace(template)
	lines := desktopEntryLines(rendered)
	if len(d.BinaryTargets) == 0 {
		return lines
	}
	for index, line := range lines {
		if !strings.HasPrefix(line, "Exec=") {
			continue
		}
		value := strings.TrimPrefix(line, "Exec=")
		rest := ""
		if split := strings.IndexAny(value, " \t"); split >= 0 {
			rest = value[split:]
		}
		lines[index] = "Exec=\"{{HOMEBREW_PREFIX}}/bin/" + d.BinaryTargets[0] + "\"" + rest
	}
	return lines
}

func caskDesktopBlock(source, desktopTarget string) ([]string, bool) {
	lines := strings.Split(source, "\n")
	marker := "write_file \"" + desktopTarget + "\""
	start := -1
	for index, line := range lines {
		if strings.Contains(line, marker) && strings.Contains(line, "<<~EOS") {
			start = index + 1
			break
		}
	}
	if start < 0 {
		return nil, false
	}
	block := []string{}
	for _, line := range lines[start:] {
		if strings.TrimSpace(line) == "EOS" {
			return block, true
		}
		block = append(block, line)
	}
	return nil, false
}

func desktopEntryMismatch(expected, actual []string) string {
	limit := len(expected)
	if len(actual) < limit {
		limit = len(actual)
	}
	for index := 0; index < limit; index++ {
		if expected[index] != actual[index] {
			return fmt.Sprintf("desktop entry does not match the rendered template: expected %q, got %q", expected[index], actual[index])
		}
	}
	if len(actual) < len(expected) {
		return fmt.Sprintf("desktop entry does not match the rendered template: missing %q", expected[limit])
	}
	if len(actual) > len(expected) {
		return fmt.Sprintf("desktop entry does not match the rendered template: unexpected %q", actual[limit])
	}
	return ""
}

func checkAppImageCask(d *descriptor.AppImageDescriptor, source string) []string {
	problems := []string{}
	require := func(condition bool, message string) {
		if !condition {
			problems = append(problems, message)
		}
	}
	require(strings.Contains(source, "cask \""+d.Cask+"\" do"), "cask token does not match the file")
	versionMatches := versionStanza.FindAllStringSubmatch(source, -1)
	require(len(versionMatches) == 1, fmt.Sprintf("expected one version stanza, found %d", len(versionMatches)))
	arm64 := arm64SHA256.FindAllStringSubmatch(source, -1)
	x86 := x86SHA256.FindAllStringSubmatch(source, -1)
	single := singleSHA256.FindAllStringSubmatch(source, -1)
	if isDualArch(d.Architectures) {
		require(len(arm64) == 1, fmt.Sprintf("expected one arm64_linux sha256, found %d", len(arm64)))
		require(len(x86) == 1, fmt.Sprintf("expected one x86_64_linux sha256, found %d", len(x86)))
		require(len(single) == 0, fmt.Sprintf("dual-arch cask must not carry a single sha256 (found %d)", len(single)))
		archMapping := "arch arm: \"" + arch.AppImageArch[arch.Arm64] + "\", intel: \"" + arch.AppImageArch[arch.Amd64] + "\""
		require(strings.Contains(source, archMapping), "missing arch mapping: "+archMapping)
	} else {
		architecture, err := singleArch(d.Architectures)
		brewArch := ""
		if err == nil {
			brewArch = arch.BrewArch[arch.Architecture(architecture)]
		}
		require(len(arm64) == 0, fmt.Sprintf("single-arch cask must not carry arm64_linux sha256 (found %d)", len(arm64)))
		require(len(x86) == 0, fmt.Sprintf("single-arch cask must not carry x86_64_linux sha256 (found %d)", len(x86)))
		require(len(single) == 1, fmt.Sprintf("expected one single sha256, found %d", len(single)))
		require(strings.Contains(source, "depends_on arch: :"+brewArch), "missing depends_on arch: :"+brewArch)
		require(!strings.Contains(source, "arch arm: \"aarch64\"") && !strings.Contains(source, "arch intel: \"x86_64\""), "single-arch cask must not define an arch mapping")
	}
	expectedURL := ExpectedCaskURL(d)
	if expectedURL == "" {
		problems = append(problems, "cannot derive the expected cask URL from architectures: "+strings.Join(d.Architectures, ","))
	} else {
		require(strings.Contains(source, "url \""+expectedURL+"\""), "url does not match "+expectedURL)
	}
	require(strings.Contains(source, "^"+d.TagPrefix), "livecheck does not match the tag prefix")
	asset := ExpectedAppImageAsset(d)
	if asset == "" {
		problems = append(problems, "cannot derive the expected app_image asset from architectures: "+strings.Join(d.Architectures, ","))
	} else {
		require(strings.Contains(source, "app_image \""+asset+"\""), "missing app_image \""+asset+"\"")
	}
	for _, target := range d.BinaryTargets {
		require(strings.Contains(source, "target: \""+target+"\""), "missing binary target \""+target+"\"")
	}
	require(strings.Contains(source, "depends_on :linux"), "missing depends_on :linux")
	require(strings.Contains(source, "auto_updates false"), "missing auto_updates false")
	require(strings.Contains(source, "postflight_steps do"), "missing postflight_steps")
	launcher := LauncherID(d)
	iconTarget := ".local/share/icons/hicolor/" + d.Icon.Size + "/apps/" + d.Cask + iconExtension(d)
	require(strings.Contains(source, iconTarget), "postflight does not install the icon to "+iconTarget)
	require(strings.Contains(source, "~/"+iconTarget), "zap does not remove ~/"+iconTarget)
	require(strings.Contains(source, "name \""+d.AppName+"\""), fmt.Sprintf("cask name does not match appName \"%s\"", d.AppName))
	if d.CaskDesktopEntry == nil {
		desktopTarget := ".local/share/applications/" + launcher + ".desktop"
		require(strings.Contains(source, "write_file \""+desktopTarget+"\""), "postflight does not write "+desktopTarget)
		require(strings.Contains(source, "~/"+desktopTarget), "zap does not remove ~/"+desktopTarget)
		require(strings.Contains(source, "Name="+d.DisplayName), fmt.Sprintf("desktop entry Name does not match displayName \"%s\"", d.DisplayName))
		require(strings.Contains(source, "Comment="+d.Comment), fmt.Sprintf("desktop entry Comment does not match comment \"%s\"", d.Comment))
		require(strings.Contains(source, "Icon="+launcher), fmt.Sprintf("desktop entry Icon does not match \"%s\"", launcher))
		if expected := expectedCaskDesktopEntryLines(d); len(expected) > 0 {
			block, ok := caskDesktopBlock(source, desktopTarget)
			if !ok {
				problems = append(problems, "desktop entry block was not found for "+desktopTarget)
			} else if mismatch := desktopEntryMismatch(expected, desktopEntryLines(strings.Join(block, "\n"))); mismatch != "" {
				problems = append(problems, mismatch)
			}
		}
		if launcher != d.Cask {
			legacy := ".local/share/applications/" + d.Cask + ".desktop"
			require(strings.Contains(source, "remove \""+legacy+"\", base: :home"), "postflight does not remove the pre-rename entry "+legacy)
		}
	} else {
		entry := d.CaskDesktopEntry
		entryName := entry.From
		if index := strings.LastIndex(entry.From, "/"); index >= 0 {
			entryName = entry.From[index+1:]
		}
		desktopTarget := ".local/share/applications/" + entryName
		entryPattern := regexp.QuoteMeta(entry.From)
		require(strings.Contains(source, "squashfs-root/"+entry.From), "postflight does not read squashfs-root/"+entry.From)
		require(strings.Contains(source, "^"+entry.Exec), "postflight does not rewrite "+entry.Exec)
		copyPattern := regexp.MustCompile("copy \"[^\"]*squashfs-root/" + entryPattern + "\"")
		require(copyPattern.MatchString(source), "postflight does not install squashfs-root/"+entry.From)
		require(strings.Contains(source, "\""+desktopTarget+"\""), "postflight does not install "+desktopTarget)
		require(strings.Contains(source, "~/"+desktopTarget), "zap does not remove ~/"+desktopTarget)
		require(!strings.Contains(source, "write_file \".local/share/applications/"), "cask must not also write a generated desktop entry")
	}
	return problems
}

// CheckCask returns the problems tying a cask to its descriptor.
func CheckCask(d descriptor.Descriptor, source string) []string {
	switch value := d.(type) {
	case *descriptor.FontDescriptor:
		if value != nil {
			return checkFontCask(value, source)
		}
	case *descriptor.AppImageDescriptor:
		if value != nil {
			return checkAppImageCask(value, source)
		}
	}
	return []string{}
}
