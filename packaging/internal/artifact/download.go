package artifact

import (
	"encoding/hex"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/fsutil"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

// PayloadExpectation pins what the caller knows about the payload.
type PayloadExpectation struct {
	SHA256 string
	SHA512 string
	Size   *int64
}

// FetchVerifiedOptions configures the shared download path.
type FetchVerifiedOptions struct {
	AllowedHosts []string
	Label        string
	HostLabel    string
	Redirect     string
	Timeout      time.Duration
	MaxBytes     int64
}

// FetchedPayload is the downloaded body and its final URL.
type FetchedPayload struct {
	Bytes    []byte
	FinalURL *url.URL
}

// FetchVerified fetches a URL and enforces HTTPS, host allow-list and size cap.
func FetchVerified(client *Client, rawURL string, options FetchVerifiedOptions) (FetchedPayload, error) {
	maxBytes := options.MaxBytes
	if maxBytes <= 0 {
		maxBytes = guard.MaxPayloadBytes
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	redirect := options.Redirect
	if redirect == "" {
		redirect = "follow"
	}
	hostLabel := options.HostLabel
	if hostLabel == "" {
		hostLabel = "download"
	}
	initialURL, err := url.Parse(rawURL)
	if err != nil {
		return FetchedPayload{}, &guard.GuardViolationError{
			Message: fmt.Sprintf("%s has an invalid URL: %s", options.Label, rawURL),
		}
	}
	if err := validateFetchURL(initialURL, FetchOptions{AllowedHosts: options.AllowedHosts, HostLabel: hostLabel}); err != nil {
		return FetchedPayload{}, err
	}
	response, err := client.fetcher()(rawURL, FetchOptions{
		Redirect:     redirect,
		Timeout:      timeout,
		AllowedHosts: options.AllowedHosts,
		HostLabel:    hostLabel,
	})
	if err != nil {
		return FetchedPayload{}, err
	}
	handedOff := false
	defer func() {
		if !handedOff && response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
	}()
	if response.Status < 200 || response.Status >= 300 {
		return FetchedPayload{}, HTTPFailure(
			response.Status,
			response.Header,
			fmt.Sprintf("%s download failed (%d) for %s", options.Label, response.Status, rawURL),
			client.now(),
		)
	}
	finalURL := response.URL
	if finalURL == nil {
		finalURL, err = url.Parse(rawURL)
		if err != nil {
			return FetchedPayload{}, err
		}
	}
	if finalURL.Scheme != "https" {
		return FetchedPayload{}, &guard.GuardViolationError{
			Message: fmt.Sprintf("%s redirected to non-HTTPS URL (%s:) for %s", options.Label, finalURL.Scheme, rawURL),
		}
	}
	if err := guard.HostAllowed(finalURL, options.AllowedHosts, hostLabel); err != nil {
		return FetchedPayload{}, err
	}
	if rawLength := response.Header.Get("Content-Length"); rawLength != "" {
		if length, parseErr := strconv.ParseFloat(strings.TrimSpace(rawLength), 64); parseErr == nil && !math.IsNaN(length) && !math.IsInf(length, 0) && length > float64(maxBytes) {
			return FetchedPayload{}, &guard.GuardViolationError{
				Message: fmt.Sprintf("%s too large (Content-Length %s) for %s", options.Label, strconv.FormatFloat(length, 'f', -1, 64), rawURL),
			}
		}
	}
	body, err := ReadPayload(response, maxBytes, ReadPayloadOptions{})
	handedOff = true
	if err != nil {
		return FetchedPayload{}, err
	}
	return FetchedPayload{Bytes: body, FinalURL: finalURL}, nil
}

// VerifyPayload checks size, SHA-256 and SHA-512 in that order.
func VerifyPayload(bytes []byte, expected PayloadExpectation, label string) error {
	if expected.Size != nil && int64(len(bytes)) != *expected.Size {
		return &ChecksumMismatchError{
			Message: fmt.Sprintf("%s size mismatch: expected %d, got %d", label, *expected.Size, len(bytes)),
		}
	}
	if expected.SHA256 != "" {
		actual := SHA256Digest(bytes)
		if !DigestMatchesHex(expected.SHA256, actual) {
			return &ChecksumMismatchError{
				Message: fmt.Sprintf("%s SHA256 mismatch: expected %s, got %s", label, expected.SHA256, hex.EncodeToString(actual)),
			}
		}
	}
	if expected.SHA512 != "" {
		actual := SHA512Digest(bytes)
		if !DigestMatchesBase64(expected.SHA512, actual) {
			return &ChecksumMismatchError{
				Message: fmt.Sprintf("%s SHA512 mismatch against the upstream update feed", label),
			}
		}
	}
	return nil
}

// DownloadVerified downloads, verifies and atomically writes a payload.
func DownloadVerified(client *Client, rawURL, destination string, expected PayloadExpectation, options FetchVerifiedOptions) error {
	fetched, err := FetchVerified(client, rawURL, options)
	if err != nil {
		return err
	}
	if err := VerifyPayload(fetched.Bytes, expected, options.Label); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(destination, fetched.Bytes, 0o600)
}
