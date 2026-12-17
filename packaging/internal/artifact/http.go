package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

// DefaultBodyIdleTimeout bounds the wait for the next body chunk, not the whole
// transfer.
const DefaultBodyIdleTimeout = 60 * time.Second

// FetchOptions configures one transport attempt.
type FetchOptions struct {
	Headers      map[string]string
	Redirect     string
	Timeout      time.Duration
	AllowedHosts []string
	HostLabel    string
	Context      context.Context
}

func validateFetchURL(target *url.URL, options FetchOptions) error {
	label := options.HostLabel
	if label == "" {
		label = "download"
	}
	if target == nil || target.Scheme != "https" {
		scheme := ""
		raw := ""
		if target != nil {
			scheme = target.Scheme
			raw = target.String()
		}
		return &guard.GuardViolationError{
			Message: fmt.Sprintf("%s non-HTTPS URL (%s:) for %s", label, scheme, raw),
		}
	}
	return guard.HostAllowed(target, options.AllowedHosts, label)
}

// FetchResponse is the subset of an HTTP response the resolvers use.
type FetchResponse struct {
	Status int
	Header http.Header
	URL    *url.URL
	Body   io.ReadCloser
}

// FetchFunc performs one HTTP request. Tests inject a fake through Client.
type FetchFunc func(rawURL string, options FetchOptions) (*FetchResponse, error)

// Client carries the transport and clock used by the resolver graph.
type Client struct {
	Fetch FetchFunc
	Now   func() time.Time
}

// NewClient returns the production HTTP client.
func NewClient() *Client {
	return &Client{Fetch: FetchOnce, Now: time.Now}
}

func (c *Client) fetcher() FetchFunc {
	if c != nil && c.Fetch != nil {
		return c.Fetch
	}
	return FetchOnce
}

func (c *Client) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// FetchOnce makes a single attempt against a URL. Retries belong to the API
// dispatcher. timeout bounds the wait for response headers only; body reads are
// guarded by ReadPayload's idle timeout.
func FetchOnce(rawURL string, options FetchOptions) (*FetchResponse, error) {
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, &UpstreamUnavailableError{
			Message:  fmt.Sprintf("Request to %s failed: %s", rawURL, err.Error()),
			Evidence: map[string]string{"reason": "network"},
		}
	}
	if len(options.AllowedHosts) > 0 {
		if err := validateFetchURL(request.URL, options); err != nil {
			return nil, err
		}
	}
	for key, value := range options.Headers {
		request.Header.Set(key, value)
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: options.Timeout,
		DisableKeepAlives:     true,
	}
	client := &http.Client{Transport: transport}
	switch options.Redirect {
	case "error":
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("redirect not allowed")
		}
	case "manual":
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	default:
		if len(options.AllowedHosts) > 0 {
			client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return fmt.Errorf("stopped after 10 redirects")
				}
				return validateFetchURL(req.URL, options)
			}
		}
	}
	response, err := client.Do(request)
	if err != nil {
		var guardErr *guard.GuardViolationError
		if errors.As(err, &guardErr) {
			return nil, guardErr
		}
		reason := "network"
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			reason = "timeout"
		}
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			reason = "timeout"
		}
		return nil, &UpstreamUnavailableError{
			Message:  fmt.Sprintf("Request to %s failed: %s", rawURL, err.Error()),
			Evidence: map[string]string{"reason": reason},
		}
	}
	return &FetchResponse{
		Status: response.StatusCode,
		Header: response.Header,
		URL:    response.Request.URL,
		Body:   response.Body,
	}, nil
}

func headerValue(header http.Header, key string) (string, bool) {
	values, present := header[http.CanonicalHeaderKey(key)]
	if !present || len(values) == 0 {
		return "", present
	}
	return values[0], true
}

// RetryAfterSeconds normalizes Retry-After and GitHub's x-ratelimit-reset to
// whole seconds from now.
func RetryAfterSeconds(header http.Header, now time.Time) *int {
	if raw, present := headerValue(header, "retry-after"); present {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			value := 0
			return &value
		}
		if seconds, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds >= 0 {
			value := int(math.Ceil(seconds))
			return &value
		}
		if date, err := http.ParseTime(trimmed); err == nil {
			value := int(math.Ceil(date.Sub(now).Seconds()))
			if value < 0 {
				value = 0
			}
			return &value
		}
	}
	if raw, present := headerValue(header, "x-ratelimit-reset"); present {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			value := 0
			return &value
		}
		if epoch, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(epoch) && !math.IsInf(epoch, 0) {
			value := int(math.Ceil(epoch - float64(now.UnixMilli())/1000.0))
			if value < 0 {
				value = 0
			}
			return &value
		}
	}
	return nil
}

// HTTPFailure classifies a non-2xx response. 429, rate-limited 403 and 5xx are
// transient; every other status stays a plain HTTPStatusError.
func HTTPFailure(status int, header http.Header, message string, now time.Time) error {
	retryAfter := RetryAfterSeconds(header, now)
	rateLimited := status == 403 &&
		(header.Get("X-Ratelimit-Remaining") == "0" || retryAfter != nil)
	if status != 429 && !rateLimited && status < 500 {
		return &HTTPStatusError{Message: message, Status: status}
	}
	evidence := map[string]string{"http_status": strconv.Itoa(status)}
	if rateLimited {
		evidence["rate_limited"] = "true"
	}
	if retryAfter != nil {
		evidence["retry_after_seconds"] = strconv.Itoa(*retryAfter)
	}
	return &UpstreamUnavailableError{Message: message, Evidence: evidence}
}

// ReadPayloadOptions configures the idle-progress guard.
type ReadPayloadOptions struct {
	IdleTimeout time.Duration
}

// ReadPayload streams a response body under an idle-progress guard and a byte
// cap.
func ReadPayload(response *FetchResponse, maxBytes int64, options ReadPayloadOptions) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = guard.MaxPayloadBytes
	}
	idle := options.IdleTimeout
	if idle <= 0 {
		idle = DefaultBodyIdleTimeout
	}
	urlLabel := ""
	if response != nil && response.URL != nil {
		urlLabel = response.URL.String()
	}
	if response == nil || response.Body == nil {
		return []byte{}, nil
	}
	body := response.Body
	type readEvent struct {
		data []byte
		err  error
	}
	events := make(chan readEvent)
	done := make(chan struct{})
	go func() {
		defer close(events)
		buffer := make([]byte, 32*1024)
		for {
			n, err := body.Read(buffer)
			if n > 0 {
				chunk := append([]byte(nil), buffer[:n]...)
				select {
				case events <- readEvent{data: chunk}:
				case <-done:
					return
				}
			}
			if err != nil {
				select {
				case events <- readEvent{err: err}:
				case <-done:
				}
				return
			}
		}
	}()
	var chunks [][]byte
	var total int64
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				_ = body.Close()
				return bytes.Join(chunks, nil), nil
			}
			if len(event.data) > 0 {
				total += int64(len(event.data))
				if total > maxBytes {
					close(done)
					_ = body.Close()
					return nil, &guard.GuardViolationError{
						Message: fmt.Sprintf("Payload exceeds size cap (%d bytes) for %s", maxBytes, urlLabel),
					}
				}
				chunks = append(chunks, event.data)
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(idle)
				continue
			}
			if event.err != nil {
				if errors.Is(event.err, io.EOF) {
					_ = body.Close()
					return bytes.Join(chunks, nil), nil
				}
				close(done)
				_ = body.Close()
				return nil, &UpstreamUnavailableError{
					Message:  fmt.Sprintf("Reading %s failed: %s", urlLabel, event.err.Error()),
					Evidence: map[string]string{"reason": "network"},
				}
			}
		case <-timer.C:
			close(done)
			_ = body.Close()
			return nil, &UpstreamUnavailableError{
				Message:  fmt.Sprintf("No bytes from %s for %dms", urlLabel, idle.Milliseconds()),
				Evidence: map[string]string{"reason": "timeout"},
			}
		}
	}
}

// SHA256Hex returns the lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256Digest returns the raw SHA-256 digest.
func SHA256Digest(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

// SHA512Digest returns the raw SHA-512 digest.
func SHA512Digest(data []byte) []byte {
	sum := sha512.Sum512(data)
	return sum[:]
}

// DigestMatchesHex compares a hex digest in constant time.
func DigestMatchesHex(expectedHex string, actual []byte) bool {
	expected, err := hex.DecodeString(expectedHex)
	if err != nil || len(expected) != len(actual) {
		return false
	}
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

// DigestMatchesBase64 compares a base64 digest in constant time.
func DigestMatchesBase64(expectedBase64 string, actual []byte) bool {
	expected, err := base64.StdEncoding.DecodeString(expectedBase64)
	if err != nil || len(expected) != len(actual) {
		return false
	}
	return subtle.ConstantTimeCompare(expected, actual) == 1
}
