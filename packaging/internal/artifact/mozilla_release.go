package artifact

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/placeholder"
)

const (
	MaxKeyBytes       = 1024 * 1024
	MaxSignatureBytes = 64 * 1024
)

var fingerprintPattern = regexp.MustCompile("^[0-9A-Fa-f]{40}$")

// SignatureVerificationError marks a signature that does not verify over the
// bytes (a release problem, reported as not-ready).
type SignatureVerificationError struct{ Message string }

func (e *SignatureVerificationError) Error() string { return e.Message }

type cappedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	remaining := c.limit - c.buffer.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = c.buffer.Write(p[:remaining])
		return len(p), nil
	}
	return c.buffer.Write(p)
}

func runExternal(timeout time.Duration, name string, args []string, stdin []byte) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = guard.TokenFreeEnv(os.Environ())
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	stdout := &cappedBuffer{limit: 1 << 20}
	stderr := &cappedBuffer{limit: 1 << 20}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return stdout.buffer.Bytes(), stderr.buffer.Bytes(), fmt.Errorf("context deadline exceeded")
		}
		return stdout.buffer.Bytes(), stderr.buffer.Bytes(), err
	}
	return stdout.buffer.Bytes(), stderr.buffer.Bytes(), nil
}

// ResolveKeyPath resolves a descriptor key path inside the tap repository.
func ResolveKeyPath(repoRoot, keyPath string) (string, error) {
	rootAbs, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)
	resolved := keyPath
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(rootAbs, resolved)
	}
	resolved = filepath.Clean(resolved)
	if resolved == rootAbs || !strings.HasPrefix(resolved, rootAbs+string(filepath.Separator)) {
		return "", fmt.Errorf("release key path must be inside the tap repository: %s", keyPath)
	}
	resolved, err = guard.Inside(resolved, rootAbs, "release key path")
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("release key is not a regular file: %s", keyPath)
	}
	if info.Size() > MaxKeyBytes {
		return "", fmt.Errorf("release key is too large: %s", keyPath)
	}
	return resolved, nil
}

// VerifySigningKey checks that the pinned key file carries the fingerprint.
func VerifySigningKey(keyPath, expectedFingerprint string) error {
	stdout, stderr, runErr := runExternal(10*time.Second, "gpg", []string{"--batch", "--show-keys", "--with-colons", keyPath}, nil)
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return fmt.Errorf("Could not inspect pinned signing key: %s", strings.TrimSpace(string(stderr)))
		}
		return fmt.Errorf("Could not inspect pinned signing key: %s", runErr.Error())
	}
	fingerprints := []string{}
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "fpr:") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) > 9 {
			fingerprints = append(fingerprints, strings.ToUpper(parts[9]))
		}
	}
	expected := strings.ToUpper(expectedFingerprint)
	for _, fingerprint := range fingerprints {
		if fingerprint == expected {
			return nil
		}
	}
	return fmt.Errorf("Pinned signing key does not contain expected fingerprint %s", expectedFingerprint)
}

func keyringFor(keyPath, outputDir string) (string, error) {
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		return "", err
	}
	head := raw
	if len(head) > 64 {
		head = head[:64]
	}
	armored := bytes.Contains(head, []byte("BEGIN PGP PUBLIC KEY BLOCK"))
	keyringPath := filepath.Join(outputDir, "release-key.gpg")
	if !armored {
		if err := atomicfile.Write(keyringPath, raw, 0o600); err != nil {
			return "", err
		}
		return keyringPath, nil
	}
	stdout, stderr, runErr := runExternal(10*time.Second, "gpg", []string{"--batch", "--dearmor"}, raw)
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return "", fmt.Errorf("Could not dearmor the pinned signing key: %s", strings.TrimSpace(string(stderr)))
		}
		return "", fmt.Errorf("Could not dearmor the pinned signing key: %s", runErr.Error())
	}
	if err := atomicfile.Write(keyringPath, stdout, 0o600); err != nil {
		return "", err
	}
	return keyringPath, nil
}

// VerifyDetachedSignature verifies a detached signature with gpgv.
func VerifyDetachedSignature(dataPath, signaturePath, keyPath, expectedFingerprint, outputDir string) error {
	if err := VerifySigningKey(keyPath, expectedFingerprint); err != nil {
		return err
	}
	keyringPath, err := keyringFor(keyPath, outputDir)
	if err != nil {
		return err
	}
	stdout, stderr, runErr := runExternal(30*time.Second, "gpgv", []string{"--status-fd=1", "--keyring", keyringPath, signaturePath, dataPath}, nil)
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return &SignatureVerificationError{
				Message: fmt.Sprintf("Release signature verification failed: %s", strings.TrimSpace(string(stderr))),
			}
		}
		return fmt.Errorf("Release signature verification failed: %s", runErr.Error())
	}
	expected := strings.ToUpper(expectedFingerprint)
	signedByExpected := false
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "[GNUPG:] VALIDSIG ") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "[GNUPG:] VALIDSIG "))
		if len(fields) == 0 {
			continue
		}
		if strings.ToUpper(fields[0]) == expected || strings.ToUpper(fields[len(fields)-1]) == expected {
			signedByExpected = true
			break
		}
	}
	if !signedByExpected {
		return &SignatureVerificationError{
			Message: fmt.Sprintf("Release signature verification failed: signature was not made by the pinned key %s", expected),
		}
	}
	return nil
}

// ResolveWithMozillaRelease resolves a signed Mozilla release artifact.
func ResolveWithMozillaRelease(client *Client, artifact *descriptor.MozillaReleaseArtifact, request ResolveRequest) (ResolveOutcome, error) {
	if err := guard.Matches(request.RequestedVersion, guard.DebVersion, "requested version"); err != nil {
		return ResolveOutcome{}, err
	}
	if err := guard.PackageName(artifact.PackageName, "package name"); err != nil {
		return ResolveOutcome{}, err
	}
	if err := guard.Matches(artifact.Fingerprint, fingerprintPattern, "key fingerprint"); err != nil {
		return ResolveOutcome{}, err
	}
	keyPath, err := ResolveKeyPath(request.RepoRoot, artifact.KeyPath)
	if err != nil {
		return ResolveOutcome{}, err
	}
	if err := VerifySigningKey(keyPath, artifact.Fingerprint); err != nil {
		return ResolveOutcome{}, err
	}
	output, err := PrepareOutput(request)
	if err != nil {
		return ResolveOutcome{}, err
	}
	appimageArch := arch.AppImageArch[request.Architecture]
	values := map[string]string{
		"version":       request.RequestedVersion,
		"arch":          string(request.Architecture),
		"appimage_arch": appimageArch,
	}
	parsedURL, err := guard.AssertHTTPSURL(placeholder.SubstitutePlaceholders(artifact.URLTemplate, values), "release tarball URL")
	if err != nil {
		return ResolveOutcome{}, err
	}
	signatureValues := map[string]string{
		"version":       request.RequestedVersion,
		"arch":          string(request.Architecture),
		"appimage_arch": appimageArch,
		"url":           parsedURL.String(),
	}
	signatureURL, err := guard.AssertHTTPSURL(placeholder.SubstitutePlaceholders(artifact.SignatureTemplate, signatureValues), "release signature URL")
	if err != nil {
		return ResolveOutcome{}, err
	}
	if signatureURL.Hostname() != parsedURL.Hostname() {
		return ResolveOutcome{}, fmt.Errorf("release signature host %s does not match the tarball host %s", signatureURL.Hostname(), parsedURL.Hostname())
	}
	allowedHosts := []string{parsedURL.Hostname()}
	signatureFetched, err := FetchVerified(client, signatureURL.String(), FetchVerifiedOptions{
		AllowedHosts: allowedHosts,
		Label:        "Release signature",
		HostLabel:    "release signature",
		Timeout:      30 * time.Second,
		MaxBytes:     MaxSignatureBytes,
	})
	if err != nil {
		if IsNotFound(err) {
			return NotReady(fmt.Sprintf("no published release tarball or signature for %s", request.RequestedVersion)), nil
		}
		return ResolveOutcome{}, err
	}
	payloadFetched, err := FetchVerified(client, parsedURL.String(), FetchVerifiedOptions{
		AllowedHosts: allowedHosts,
		Label:        "Release tarball",
		HostLabel:    "release tarball",
		Timeout:      60 * time.Second,
	})
	if err != nil {
		if IsNotFound(err) {
			return NotReady(fmt.Sprintf("no published release tarball or signature for %s", request.RequestedVersion)), nil
		}
		return ResolveOutcome{}, err
	}
	extension := assetExtension(parsedURL.Path)
	verifyDir, err := os.MkdirTemp(output.OutputDir, ".verify-*")
	if err != nil {
		return ResolveOutcome{}, err
	}
	defer os.RemoveAll(verifyDir)
	payloadName := fmt.Sprintf("%s_%s_%s%s", artifact.PackageName, request.RequestedVersion, request.Architecture, extension)
	signatureName := fmt.Sprintf("%s_%s_%s.sig", artifact.PackageName, request.RequestedVersion, request.Architecture)
	verifyPayloadPath := filepath.Join(verifyDir, payloadName)
	verifySignaturePath := filepath.Join(verifyDir, signatureName)
	if err := atomicfile.Write(verifySignaturePath, signatureFetched.Bytes, 0o600); err != nil {
		return ResolveOutcome{}, err
	}
	if err := atomicfile.Write(verifyPayloadPath, payloadFetched.Bytes, 0o600); err != nil {
		return ResolveOutcome{}, err
	}
	verifyErr := VerifyDetachedSignature(verifyPayloadPath, verifySignaturePath, keyPath, artifact.Fingerprint, verifyDir)
	if verifyErr != nil {
		var signatureErr *SignatureVerificationError
		if errors.As(verifyErr, &signatureErr) {
			return NotReady(signatureErr.Message), nil
		}
		return ResolveOutcome{}, verifyErr
	}
	size, err := guard.PositiveSize(int64(len(payloadFetched.Bytes)), guard.MaxPayloadBytes, "release tarball size")
	if err != nil {
		return ResolveOutcome{}, err
	}
	sha256 := SHA256Hex(payloadFetched.Bytes)
	if _, err := guard.SHA256Hex(sha256, "release tarball sha256"); err != nil {
		return ResolveOutcome{}, err
	}
	var packagePath *string
	if !request.MetadataOnly {
		payloadPath := filepath.Join(output.OutputDir, payloadName)
		if err := os.Rename(verifyPayloadPath, payloadPath); err != nil {
			return ResolveOutcome{}, err
		}
		packagePath = &payloadPath
	}
	md := makeMetadata(
		artifact.PackageName,
		request.RequestedVersion,
		request.Architecture,
		strings.TrimLeft(parsedURL.EscapedPath(), "/"),
		sha256,
		size,
		parsedURL.Scheme+"://"+parsedURL.Host,
		packagePath,
	)
	if err := metadata.WriteMetadata(output.MetadataPath, md); err != nil {
		return ResolveOutcome{}, err
	}
	return Ready(md), nil
}
