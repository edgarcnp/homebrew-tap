package artifact

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
)

func TestVerifyPayload(t *testing.T) {
	payload := []byte("payload")
	sizeOne := int64(1)
	var mismatch *core.ChecksumMismatchError
	if err := VerifyPayload(payload, PayloadExpectation{Size: &sizeOne}, "asset"); !errors.As(err, &mismatch) || !strings.Contains(err.Error(), "size mismatch") {
		t.Errorf("size mismatch = %v", err)
	}
	if err := VerifyPayload(payload, PayloadExpectation{Sha256: strings.Repeat("0", 64)}, "asset"); !errors.As(err, &mismatch) || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Errorf("sha256 mismatch = %v", err)
	}
	digest := Sha256Hex(payload)
	size := int64(len(payload))
	if err := VerifyPayload(payload, PayloadExpectation{Sha256: digest, Size: &size}, "asset"); err != nil {
		t.Errorf("valid payload = %v", err)
	}
	sha512 := Sha512Digest(payload)
	if err := VerifyPayload(payload, PayloadExpectation{Sha512: base64Encode(sha512)}, "asset"); err != nil {
		t.Errorf("sha512 valid = %v", err)
	}
	other := base64Encode(Sha512Digest([]byte("other")))
	if err := VerifyPayload(payload, PayloadExpectation{Sha512: other}, "asset"); !errors.As(err, &mismatch) {
		t.Errorf("sha512 mismatch = %v", err)
	}
}

func TestFetchVerifiedClassification(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	busyClient := &Client{
		Fetch: func(rawURL string, options FetchOptions) (*FetchResponse, error) {
			return responseForURL(rawURL, 503, []byte("nope")), nil
		},
		Now: func() time.Time { return now },
	}
	_, err := FetchVerified(busyClient, "https://example.test/asset", FetchVerifiedOptions{
		AllowedHosts: []string{"example.test"},
		Label:        "Asset",
	})
	var unavailable *core.UpstreamUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Evidence["http_status"] != "503" {
		t.Errorf("503 error = %v", err)
	}

	httpClient := &Client{
		Fetch: func(rawURL string, options FetchOptions) (*FetchResponse, error) {
			return responseForURL("http://127.0.0.1/asset", 200, []byte("payload")), nil
		},
		Now: func() time.Time { return now },
	}
	_, err = FetchVerified(httpClient, "http://127.0.0.1/asset", FetchVerifiedOptions{
		AllowedHosts: []string{"127.0.0.1"},
		Label:        "Asset",
	})
	var guard *core.GuardViolationError
	if !errors.As(err, &guard) || !strings.Contains(err.Error(), "non-HTTPS") {
		t.Errorf("http error = %v", err)
	}

	offHostClient := &Client{
		Fetch: func(rawURL string, options FetchOptions) (*FetchResponse, error) {
			return responseForURL("https://evil.example/asset", 200, []byte("payload")), nil
		},
		Now: func() time.Time { return now },
	}
	_, err = FetchVerified(offHostClient, "https://good.example/asset", FetchVerifiedOptions{
		AllowedHosts: []string{"good.example"},
		Label:        "Asset",
	})
	if !errors.As(err, &guard) || !strings.Contains(err.Error(), "Unexpected download host") {
		t.Errorf("off-host error = %v", err)
	}

	redirectClient := &Client{
		Fetch: func(rawURL string, options FetchOptions) (*FetchResponse, error) {
			response := responseForURL("https://objects.githubusercontent.com/asset", 200, []byte("payload"))
			return response, nil
		},
		Now: func() time.Time { return now },
	}
	fetched, err := FetchVerified(redirectClient, "https://github.com/asset", FetchVerifiedOptions{
		AllowedHosts: []string{"github.com", "objects.githubusercontent.com"},
		Label:        "Asset",
	})
	if err != nil || string(fetched.Bytes) != "payload" {
		t.Errorf("redirect fetch = (%v, %v)", fetched.Bytes, err)
	}
	if fetched.FinalURL == nil || fetched.FinalURL.Host != "objects.githubusercontent.com" {
		t.Errorf("final URL = %v", fetched.FinalURL)
	}
}

func TestFetchVerifiedContentLengthCap(t *testing.T) {
	client := &Client{
		Fetch: func(rawURL string, options FetchOptions) (*FetchResponse, error) {
			response := responseForURL("https://example.test/asset", 200, []byte("payload"))
			response.Header.Set("Content-Length", "999999")
			return response, nil
		},
		Now: func() time.Time { return time.Unix(0, 0) },
	}
	_, err := FetchVerified(client, "https://example.test/asset", FetchVerifiedOptions{
		AllowedHosts: []string{"example.test"},
		Label:        "Asset",
		MaxBytes:     10,
	})
	var guard *core.GuardViolationError
	if !errors.As(err, &guard) || !strings.Contains(err.Error(), "too large") {
		t.Errorf("content-length error = %v", err)
	}
}

func base64Encode(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}
