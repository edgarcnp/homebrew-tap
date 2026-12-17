package guard

import "regexp"

// Regexes more than one module must agree on.
const (
	SafeIdentifierPattern      = "^[A-Za-z0-9][A-Za-z0-9._-]*$"
	AppIDPattern               = "^[a-z0-9][a-z0-9-]{0,63}$"
	SafeReferencePattern       = "^[A-Za-z0-9][A-Za-z0-9._+-]*$"
	DebVersionPattern          = "^[0-9][0-9A-Za-z.+~-]*$"
	GitHubAPIRepositoryPattern = "^https://api\\.github\\.com/repos/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$"
	GitHubReleaseFeedPattern   = "^https://api\\.github\\.com/repos/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/releases/latest/?$"
	GitHubReleasesAPIPattern   = "^https://api\\.github\\.com/repos/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/releases(?:[/?#]|$)"
)

var (
	SafeIdentifier      = regexp.MustCompile(SafeIdentifierPattern)
	AppID               = regexp.MustCompile(AppIDPattern)
	SafeReference       = regexp.MustCompile(SafeReferencePattern)
	DebVersion          = regexp.MustCompile(DebVersionPattern)
	GitHubAPIRepository = regexp.MustCompile(GitHubAPIRepositoryPattern)
	GitHubReleaseFeed   = regexp.MustCompile(GitHubReleaseFeedPattern)
	GitHubReleasesAPI   = regexp.MustCompile(GitHubReleasesAPIPattern)
)
