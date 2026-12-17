package artifact

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

var sha256DigestPattern = regexp.MustCompile("(?i)^sha256:([0-9a-f]{64})$")

// NormalizeTagVersion strips a leading v and validates the Debian version.
func NormalizeTagVersion(tag string) (string, error) {
	version := strings.TrimPrefix(tag, "v")
	if err := guard.Matches(version, guard.DebVersion, "release tag version"); err != nil {
		return "", err
	}
	return version, nil
}

// IsSha256Digest reports whether a release asset digest is a sha256 digest.
func IsSha256Digest(value string) bool {
	return sha256DigestPattern.MatchString(value)
}

// ParseSha256Digest normalizes a release asset digest to lowercase hex.
func ParseSha256Digest(digest string) (string, error) {
	match := sha256DigestPattern.FindStringSubmatch(digest)
	if len(match) < 2 {
		return "", fmt.Errorf("Release asset digest is not a sha256 digest: %s", digest)
	}
	return strings.ToLower(match[1]), nil
}
