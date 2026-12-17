package guard

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// MaxPayloadBytes is the download size cap.
const MaxPayloadBytes int64 = 512 * 1024 * 1024

// GitHubAssetHosts are the hosts GitHub serves release assets from.
var GitHubAssetHosts = []string{
	"github.com",
	"objects.githubusercontent.com",
	"github-releases.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

// IsRecord narrows parsed JSON to a plain object.
func IsRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	return record, ok
}

func SingleLine(value, label string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", fmt.Errorf("%s must not contain newlines or NUL bytes", label)
	}
	return value, nil
}

func Matches(value string, pattern *regexp.Regexp, label string) error {
	if !pattern.MatchString(value) {
		return fmt.Errorf("Invalid %s: %s", label, value)
	}
	return nil
}

func SafeName(value, label string) error {
	return Matches(value, SafeIdentifier, label)
}

func PackageName(value, label string) error {
	return Matches(value, SafeReference, label)
}

var sha256HexPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func Sha256Hex(value, label string) (string, error) {
	if err := Matches(value, sha256HexPattern, label); err != nil {
		return "", err
	}
	return value, nil
}

// AssertHTTPSURL requires an absolute https URL with no query or fragment.
func AssertHTTPSURL(raw, label string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("Invalid %s: %s", label, raw)
	}
	if parsed.Scheme != "https" {
		return nil, fmt.Errorf("%s must be https (got %s:): %s", label, parsed.Scheme, raw)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("%s must not contain a query or fragment: %s", label, raw)
	}
	return parsed, nil
}

// HostAllowed checks url.Host (with any port) against an allow-list. A miss is
// a permanent guard violation.
func HostAllowed(u *url.URL, allowed []string, label string) error {
	for _, host := range allowed {
		if u.Host == host {
			return nil
		}
	}
	return &GuardViolationError{Message: fmt.Sprintf("Unexpected %s host (%s)", label, u.Host)}
}

// Inside resolves child and parent and requires containment.
func Inside(child, parent, label string) (string, error) {
	resolvedChild, err := filepath.Abs(child)
	if err != nil {
		return "", err
	}
	resolvedParent, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	resolvedChild = filepath.Clean(resolvedChild)
	resolvedParent = filepath.Clean(resolvedParent)
	if resolvedChild != resolvedParent && !strings.HasPrefix(resolvedChild, resolvedParent+string(filepath.Separator)) {
		return "", fmt.Errorf("%s must be inside %s", label, resolvedParent)
	}
	return resolvedChild, nil
}

func PositiveSize(size, max int64, label string) (int64, error) {
	if size <= 0 || size > max {
		return 0, fmt.Errorf("%s is not a sane byte count: %d", label, size)
	}
	return size, nil
}

// SameLength enforces the ELF in-place patch invariant: the replacement must
// occupy exactly as many bytes as the original.
func SameLength(from, to, label string) error {
	if len(from) != len(to) {
		return fmt.Errorf("%s patch length mismatch: %d vs %d", label, len(from), len(to))
	}
	return nil
}

// TokenFreeEnv copies an environment without GitHub tokens.
func TokenFreeEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		key := entry
		if index := strings.IndexByte(entry, '='); index >= 0 {
			key = entry[:index]
		}
		if key == "GH_TOKEN" || key == "GITHUB_TOKEN" {
			continue
		}
		out = append(out, entry)
	}
	return out
}
