package artifact

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/fsutil"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
)

const MaxDocumentBytes = 1024 * 1024

func readField(body map[string]any, field string) (any, bool) {
	var current any = body
	for _, segment := range strings.Split(field, ".") {
		record, ok := guard.IsRecord(current)
		if !ok {
			return nil, false
		}
		value, present := record[segment]
		if !present {
			return nil, false
		}
		current = value
	}
	return current, true
}

// JSONAssetSelection is the validated asset selected from an update document.
type JSONAssetSelection struct {
	Version string
	URL     string
	SHA256  string
}

// SelectJSONAsset binds an update document to the requested version.
func SelectJSONAsset(body any, artifact *descriptor.JSONAssetArtifact, requestedVersion string) (JSONAssetSelection, error) {
	if err := guard.Matches(requestedVersion, guard.DebVersion, "requested version"); err != nil {
		return JSONAssetSelection{}, err
	}
	record, ok := guard.IsRecord(body)
	if !ok {
		return JSONAssetSelection{}, fmt.Errorf("Update document is not an object")
	}
	versionRaw, present := readField(record, artifact.VersionField)
	version, ok := versionRaw.(string)
	if !present || !ok || version == "" {
		return JSONAssetSelection{}, &NotReadyError{
			Message: fmt.Sprintf("update document has no %s", artifact.VersionField),
		}
	}
	if version != requestedVersion {
		return JSONAssetSelection{}, &NotReadyError{
			Message: fmt.Sprintf("update document publishes %s; requested %s", version, requestedVersion),
		}
	}
	rawURLValue, present := readField(record, artifact.URLField)
	rawURL, ok := rawURLValue.(string)
	if !present || !ok || rawURL == "" {
		return JSONAssetSelection{}, &NotReadyError{
			Message: fmt.Sprintf("update document has no %s", artifact.URLField),
		}
	}
	rawSHAValue, present := readField(record, artifact.SHA256Field)
	rawSHA, ok := rawSHAValue.(string)
	if !present || !ok || rawSHA == "" {
		return JSONAssetSelection{}, &NotReadyError{
			Message: fmt.Sprintf("update document has no %s", artifact.SHA256Field),
		}
	}
	assetURL, err := guard.AssertHTTPSURL(rawURL, fmt.Sprintf("update document %s", artifact.URLField))
	if err != nil {
		return JSONAssetSelection{}, err
	}
	sha, err := guard.SHA256Hex(rawSHA, fmt.Sprintf("update document %s", artifact.SHA256Field))
	if err != nil {
		return JSONAssetSelection{}, err
	}
	return JSONAssetSelection{Version: version, URL: assetURL.String(), SHA256: sha}, nil
}

func jsExtname(pathname string) string {
	base := path.Base(pathname)
	ext := path.Ext(pathname)
	if ext == base && strings.HasPrefix(base, ".") {
		return ""
	}
	return ext
}

// ResolveWithJSONAsset resolves a JSON-asset artifact.
func ResolveWithJSONAsset(client *Client, artifact *descriptor.JSONAssetArtifact, request ResolveRequest) (ResolveOutcome, error) {
	if err := guard.Matches(request.RequestedVersion, guard.DebVersion, "requested version"); err != nil {
		return ResolveOutcome{}, err
	}
	endpoint, err := guard.AssertHTTPSURL(artifact.URL, "update document endpoint")
	if err != nil {
		return ResolveOutcome{}, err
	}
	if len(artifact.DownloadHosts) == 0 {
		return ResolveOutcome{}, fmt.Errorf("downloadHosts must not be empty")
	}
	for _, host := range artifact.DownloadHosts {
		if err := guard.SafeName(host, "download host"); err != nil {
			return ResolveOutcome{}, err
		}
	}
	if err := guard.PackageName(artifact.PackageName, "package name"); err != nil {
		return ResolveOutcome{}, err
	}
	output, err := PrepareOutput(request)
	if err != nil {
		return ResolveOutcome{}, err
	}
	var document any
	fetched, err := FetchVerified(client, endpoint.String(), FetchVerifiedOptions{
		AllowedHosts: []string{endpoint.Hostname()},
		Label:        "Update document",
		HostLabel:    "update document",
		Timeout:      30 * time.Second,
		MaxBytes:     MaxDocumentBytes,
	})
	if err != nil {
		if IsNotFound(err) {
			return NotReady(fmt.Sprintf("update document is not published: %s", endpoint.String())), nil
		}
		return ResolveOutcome{}, err
	}
	document, err = parseJSONBytes(fetched.Bytes)
	if err != nil {
		return ResolveOutcome{}, err
	}
	selected, err := SelectJSONAsset(document, artifact, request.RequestedVersion)
	if err != nil {
		var notReady *NotReadyError
		if errors.As(err, &notReady) {
			return NotReady(notReady.Message), nil
		}
		return ResolveOutcome{}, err
	}
	assetURL, err := guard.AssertHTTPSURL(selected.URL, "update document asset")
	if err != nil {
		return ResolveOutcome{}, err
	}
	if err := guard.HostAllowed(assetURL, artifact.DownloadHosts, "update document asset"); err != nil {
		return ResolveOutcome{}, err
	}
	extension := jsExtname(assetURL.Path)
	if strings.HasSuffix(assetURL.Path, ".tar.gz") {
		extension = ".tar.gz"
	}
	label := fmt.Sprintf("%s_%s_%s%s", artifact.PackageName, selected.Version, request.Architecture, extension)
	payload, err := FetchVerified(client, assetURL.String(), FetchVerifiedOptions{
		AllowedHosts: artifact.DownloadHosts,
		Label:        label,
		Timeout:      60 * time.Second,
	})
	if err != nil {
		if IsNotFound(err) {
			return NotReady(fmt.Sprintf("update document asset is not published: %s", assetURL.String())), nil
		}
		return ResolveOutcome{}, err
	}
	actual := SHA256Digest(payload.Bytes)
	if !DigestMatchesHex(selected.SHA256, actual) {
		return ResolveOutcome{}, &ChecksumMismatchError{
			Message: fmt.Sprintf("%s SHA256 mismatch: expected %s, got %s", label, selected.SHA256, hex.EncodeToString(actual)),
		}
	}
	size, err := guard.PositiveSize(int64(len(payload.Bytes)), guard.MaxPayloadBytes, label+" size")
	if err != nil {
		return ResolveOutcome{}, err
	}
	var packagePath *string
	if !request.MetadataOnly {
		value := filepath.Join(output.OutputDir, label)
		packagePath = &value
		if err := fsutil.WriteFileAtomic(*packagePath, payload.Bytes, 0o600); err != nil {
			return ResolveOutcome{}, err
		}
	}
	md := makeMetadata(
		artifact.PackageName,
		selected.Version,
		request.Architecture,
		strings.TrimLeft(assetURL.EscapedPath(), "/"),
		selected.SHA256,
		size,
		assetURL.Scheme+"://"+assetURL.Host,
		packagePath,
	)
	if err := metadata.WriteMetadata(output.MetadataPath, md); err != nil {
		return ResolveOutcome{}, err
	}
	return Ready(md), nil
}
