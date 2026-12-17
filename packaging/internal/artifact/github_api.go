package artifact

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

const (
	githubAPIPrefix      = "https://api.github.com/repos/"
	githubDownloadPrefix = "https://github.com/"
	releasesPerPage      = 100
	maxReleasePages      = 3
	maxReleaseListBytes  = 16 * 1024 * 1024
)

// AssertRepositoryURL pins the only GitHub API repository URL shape.
func AssertRepositoryURL(repository string) (string, error) {
	normalized := strings.TrimRight(repository, "/")
	if !guard.GitHubAPIRepository.MatchString(normalized) {
		return "", fmt.Errorf("Unsafe GitHub API repository URL: %s", repository)
	}
	return normalized, nil
}

// GitHubDownloadBase derives the release download base from the API URL.
func GitHubDownloadBase(repository string) (string, error) {
	normalized, err := AssertRepositoryURL(repository)
	if err != nil {
		return "", err
	}
	return strings.Replace(normalized, githubAPIPrefix, githubDownloadPrefix, 1) + "/releases/download", nil
}

// ReleasesAPIURL is the paginated releases endpoint.
func ReleasesAPIURL(repository string) (string, error) {
	normalized, err := AssertRepositoryURL(repository)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/releases?per_page=%d", normalized, releasesPerPage), nil
}

// FetchReleaseList walks up to three pages of releases.
func FetchReleaseList(client *Client, repository, token string) ([]map[string]any, error) {
	releases := []map[string]any{}
	for page := 1; page <= maxReleasePages; page++ {
		base, err := ReleasesAPIURL(repository)
		if err != nil {
			return nil, err
		}
		value, err := githubAPIFetch(client, fmt.Sprintf("%s&page=%d", base, page), token)
		if err != nil {
			return nil, err
		}
		batch, err := AsReleaseList(value)
		if err != nil {
			return nil, err
		}
		releases = append(releases, batch...)
		if len(batch) < releasesPerPage {
			break
		}
	}
	return releases, nil
}

func githubAPIFetch(client *Client, rawURL, token string) (any, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" {
		return nil, fmt.Errorf("URL must be https: %s", rawURL)
	}
	if parsed.Hostname() != "api.github.com" {
		return nil, fmt.Errorf("unexpected host: %s", rawURL)
	}
	if parsed.Fragment != "" {
		return nil, fmt.Errorf("URL must not contain a fragment: %s", rawURL)
	}
	headers := map[string]string{
		"User-Agent": "homebrew-tap-appimage-builder",
		"Accept":     "application/vnd.github+json",
	}
	if token != "" {
		checked, err := guard.SingleLine(token, "token")
		if err != nil {
			return nil, err
		}
		headers["Authorization"] = "Bearer " + checked
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	response, err := client.fetcher()(rawURL, FetchOptions{
		Headers:      headers,
		Redirect:     "error",
		Timeout:      30 * time.Second,
		AllowedHosts: []string{"api.github.com"},
		HostLabel:    "GitHub API",
		Context:      ctx,
	})
	if err != nil {
		return nil, err
	}
	handedOff := false
	defer func() {
		if !handedOff && response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
	}()
	if response.Status < 200 || response.Status >= 300 {
		return nil, HTTPFailure(response.Status, response.Header, fmt.Sprintf("GitHub API request failed (%d) for %s", response.Status, rawURL), client.now())
	}
	body, err := ReadPayload(response, maxReleaseListBytes, ReadPayloadOptions{})
	handedOff = true
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &UpstreamUnavailableError{
				Message:  fmt.Sprintf("GitHub API request timed out for %s", rawURL),
				Evidence: map[string]string{"reason": "timeout"},
			}
		}
		return nil, err
	}
	return parseJSONBytes(body)
}

// ReleaseAssetRecord is one release asset from the GitHub API.
type ReleaseAssetRecord struct {
	Name   string
	Digest string
	Size   int64
}

// IsPublishedRelease excludes drafts, and prereleases unless allowed.
func IsPublishedRelease(release map[string]any, allowPrerelease bool) bool {
	if draft, ok := release["draft"].(bool); ok && draft {
		return false
	}
	if allowPrerelease {
		return true
	}
	prerelease, _ := release["prerelease"].(bool)
	return !prerelease
}

// ReleaseTag returns the release tag when present.
func ReleaseTag(release map[string]any) (string, bool) {
	tag, ok := release["tag_name"].(string)
	return tag, ok
}

// ReleaseAssetMap indexes assets by name, dropping entries missing fields.
func ReleaseAssetMap(release map[string]any) map[string]ReleaseAssetRecord {
	byName := map[string]ReleaseAssetRecord{}
	assets, ok := release["assets"].([]any)
	if !ok {
		return byName
	}
	for _, raw := range assets {
		record, ok := guard.IsRecord(raw)
		if !ok {
			continue
		}
		name, ok := record["name"].(string)
		if !ok {
			continue
		}
		digest, ok := record["digest"].(string)
		if !ok {
			continue
		}
		sizeValue, present := record["size"]
		if !present {
			continue
		}
		size, sizeOK := numberToInt64(sizeValue)
		if !sizeOK {
			continue
		}
		byName[name] = ReleaseAssetRecord{Name: name, Digest: digest, Size: size}
	}
	return byName
}

// AsReleaseList validates that a JSON value is an array of release records.
func AsReleaseList(value any) ([]map[string]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("GitHub API did not return a release list")
	}
	releases := make([]map[string]any, 0, len(array))
	for _, item := range array {
		if record, ok := guard.IsRecord(item); ok {
			releases = append(releases, record)
		}
	}
	return releases, nil
}
