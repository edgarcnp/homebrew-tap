package artifact

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func TestFetchOnceSingleAttempts(t *testing.T) {
	var mu sync.Mutex
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/flaky":
			w.WriteHeader(500)
			_, _ = w.Write([]byte("boom"))
		case "/throttled":
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			_, _ = w.Write([]byte("slow down"))
		case "/missing":
			w.WriteHeader(404)
			_, _ = w.Write([]byte("nope"))
		default:
			w.WriteHeader(200)
			_, _ = w.Write([]byte("payload"))
		}
	}))
	defer server.Close()

	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/flaky", 500},
		{"/throttled", 429},
		{"/missing", 404},
	} {
		mu.Lock()
		requests = nil
		mu.Unlock()
		response, err := FetchOnce(server.URL+tc.path, FetchOptions{})
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		_ = response.Body.Close()
		if response.Status != tc.status {
			t.Errorf("%s status = %d, want %d", tc.path, response.Status, tc.status)
		}
		mu.Lock()
		count := len(requests)
		mu.Unlock()
		if count != 1 {
			t.Errorf("%s requests = %d, want 1", tc.path, count)
		}
	}
}

func TestFetchOnceTimeout(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(204)
	}))
	defer server.Close()

	_, err := FetchOnce(server.URL+"/empty", FetchOptions{Timeout: 20 * time.Millisecond})
	var unavailable *UpstreamUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("error = %v, want UpstreamUnavailableError", err)
	}
	if unavailable.Evidence["reason"] != "timeout" {
		t.Errorf("evidence = %v, want reason=timeout", unavailable.Evidence)
	}
	mu.Lock()
	count := requests
	mu.Unlock()
	if count != 1 {
		t.Errorf("requests = %d, want 1", count)
	}
}

func TestFetchOnceContextDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(204)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := FetchOnce(server.URL+"/slow", FetchOptions{Timeout: 5 * time.Second, Context: ctx})
	var unavailable *UpstreamUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Evidence["reason"] != "timeout" {
		t.Fatalf("error = %v, want timeout", err)
	}
}

func TestReadPayloadSmallAndCap(t *testing.T) {
	small := responseForURL("http://127.0.0.1/small", 200, []byte("payload"))
	bytesRead, err := ReadPayload(small, guard.MaxPayloadBytes, ReadPayloadOptions{})
	if err != nil || string(bytesRead) != "payload" {
		t.Fatalf("small = (%q, %v)", bytesRead, err)
	}

	oversized := responseForURL("http://127.0.0.1/big", 200, []byte("0123456789"))
	_, err = ReadPayload(oversized, 4, ReadPayloadOptions{})
	var guard *guard.GuardViolationError
	if !errors.As(err, &guard) || !strings.Contains(guard.Message, "size cap") {
		t.Fatalf("oversized error = %v, want GuardViolationError size cap", err)
	}
}

func TestReadPayloadTrickleAndStall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(200)
		flusher, _ := w.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}
		for index := 0; index < 6; index++ {
			time.Sleep(20 * time.Millisecond)
			_, _ = w.Write([]byte("ab"))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer server.Close()

	response, err := FetchOnce(server.URL+"/trickle", FetchOptions{Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	data, err := ReadPayload(response, guard.MaxPayloadBytes, ReadPayloadOptions{IdleTimeout: 50 * time.Millisecond})
	if err != nil || string(data) != "abababababab" {
		t.Fatalf("trickle = (%q, %v)", data, err)
	}

	stalled := responseForURL("http://127.0.0.1/stalled", 200, nil)
	stalled.Body = &stallingBody{closed: make(chan struct{})}
	_, err = ReadPayload(stalled, guard.MaxPayloadBytes, ReadPayloadOptions{IdleTimeout: 30 * time.Millisecond})
	var unavailable *UpstreamUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("stalled error = %v, want UpstreamUnavailableError", err)
	}
	if unavailable.Evidence["reason"] != "timeout" {
		t.Errorf("stalled evidence = %v", unavailable.Evidence)
	}
	if !strings.Contains(strings.ToLower(unavailable.Message), "no bytes") {
		t.Errorf("stalled message = %q", unavailable.Message)
	}
}

type stallingBody struct {
	sent   bool
	closed chan struct{}
	once   sync.Once
}

func (b *stallingBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, []byte("head")), nil
	}
	<-b.closed
	return 0, io.EOF
}

func (b *stallingBody) Close() error {
	b.once.Do(func() {
		close(b.closed)
	})
	return nil
}

func TestHTTPFailureClassification(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	headers := func(values map[string]string) http.Header {
		h := http.Header{}
		for key, value := range values {
			h.Set(key, value)
		}
		return h
	}

	throttled := HTTPFailure(429, headers(map[string]string{"retry-after": "30"}), "boom (429)", now)
	var unavailable *UpstreamUnavailableError
	if !errors.As(throttled, &unavailable) {
		t.Fatalf("429 error = %v", throttled)
	}
	if unavailable.Evidence["http_status"] != "429" || unavailable.Evidence["retry_after_seconds"] != "30" {
		t.Errorf("429 evidence = %v", unavailable.Evidence)
	}

	serverError := HTTPFailure(503, http.Header{}, "boom (503)", now)
	if !errors.As(serverError, &unavailable) || unavailable.Evidence["http_status"] != "503" {
		t.Errorf("503 error = %v", serverError)
	}

	secondary := HTTPFailure(403, headers(map[string]string{
		"x-ratelimit-remaining": "12",
		"retry-after":           "20",
	}), "boom (403)", now)
	if !errors.As(secondary, &unavailable) || unavailable.Evidence["rate_limited"] != "true" || unavailable.Evidence["retry_after_seconds"] != "20" {
		t.Errorf("secondary 403 error = %v", secondary)
	}

	reset := now.Unix() + 60
	limited := HTTPFailure(403, headers(map[string]string{
		"x-ratelimit-remaining": "0",
		"x-ratelimit-reset":     strconv.FormatInt(reset, 10),
	}), "boom (403)", now)
	if !errors.As(limited, &unavailable) || unavailable.Evidence["http_status"] != "403" || unavailable.Evidence["rate_limited"] != "true" {
		t.Errorf("limited 403 error = %v", limited)
	}
	if unavailable.Evidence["retry_after_seconds"] != "60" {
		t.Errorf("limited retry hint = %v", unavailable.Evidence["retry_after_seconds"])
	}

	missing := HTTPFailure(404, http.Header{}, "boom (404)", now)
	var statusErr *HttpStatusError
	if !errors.As(missing, &statusErr) || statusErr.Status != 404 {
		t.Errorf("404 error = %v, want HttpStatusError", missing)
	}
	if _, isUnavailable := missing.(*UpstreamUnavailableError); isUnavailable {
		t.Errorf("404 should not be UpstreamUnavailableError")
	}
}

func TestHashingHelpers(t *testing.T) {
	bytesData := []byte("hello")
	hexDigest := Sha256Hex(bytesData)
	if hexDigest != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Errorf("sha256 = %s", hexDigest)
	}
	if !DigestMatchesHex(hexDigest, Sha256Digest(bytesData)) {
		t.Error("DigestMatchesHex returned false for matching digest")
	}
	if DigestMatchesHex(strings.Repeat("0", 64), Sha256Digest(bytesData)) {
		t.Error("DigestMatchesHex matched wrong digest")
	}
	if DigestMatchesHex("abc", Sha256Digest(bytesData)) {
		t.Error("DigestMatchesHex matched malformed digest")
	}
	base64Digest := base64.StdEncoding.EncodeToString(Sha512Digest(bytesData))
	if !DigestMatchesBase64(base64Digest, Sha512Digest(bytesData)) {
		t.Error("DigestMatchesBase64 returned false for matching digest")
	}
}

func responseForURL(rawURL string, status int, body []byte) *FetchResponse {
	parsed, _ := url.Parse(rawURL)
	return &FetchResponse{
		Status: status,
		Header: http.Header{},
		URL:    parsed,
		Body:   io.NopCloser(bytes.NewReader(body)),
	}
}
