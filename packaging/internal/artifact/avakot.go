package artifact

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/placeholder"
)

// AvakotAsset is one selected avakot manifest asset.
type AvakotAsset struct {
	URL    string
	SHA256 string
	Size   *int64
}

// SelectedAvakot is a validated avakot selection.
type SelectedAvakot struct {
	Version        string
	Repository     string
	RepositoryPath string
	Asset          AvakotAsset
}

// SelectAvakotAsset validates an avakot manifest and selects the named asset.
func SelectAvakotAsset(body any, assetName string, downloadHosts []string, requestedVersion string) (SelectedAvakot, error) {
	record, ok := guard.IsRecord(body)
	if !ok {
		return SelectedAvakot{}, fmt.Errorf("Avakot manifest is not an object")
	}
	versionRaw, ok := record["version"].(string)
	if !ok || !guard.DebVersion.MatchString(versionRaw) {
		return SelectedAvakot{}, fmt.Errorf("Avakot manifest has no sane version: %s", jsString(record["version"]))
	}
	if versionRaw != requestedVersion {
		return SelectedAvakot{}, &NotReadyError{
			Message: fmt.Sprintf("avakot manifest publishes %s; requested %s", versionRaw, requestedVersion),
		}
	}
	artifacts, ok := guard.IsRecord(record["artifacts"])
	if !ok {
		return SelectedAvakot{}, fmt.Errorf("Avakot manifest has no artifacts map")
	}
	entry, ok := guard.IsRecord(artifacts[assetName])
	if !ok {
		return SelectedAvakot{}, &NotReadyError{
			Message: fmt.Sprintf("avakot manifest has no entry for %s", assetName),
		}
	}
	entryVersion, ok := entry["version"].(string)
	if !ok || entryVersion != versionRaw {
		return SelectedAvakot{}, &NotReadyError{
			Message: fmt.Sprintf("avakot manifest %s version %s does not match %s", assetName, jsString(entry["version"]), versionRaw),
		}
	}
	rawURL, ok := entry["url"].(string)
	if !ok || rawURL == "" {
		return SelectedAvakot{}, &NotReadyError{
			Message: fmt.Sprintf("avakot manifest %s has no url", assetName),
		}
	}
	assetURL, err := guard.AssertHTTPSURL(rawURL, fmt.Sprintf("Avakot manifest %s url", assetName))
	if err != nil {
		return SelectedAvakot{}, err
	}
	if err := guard.HostAllowed(assetURL, downloadHosts, "update manifest asset"); err != nil {
		return SelectedAvakot{}, err
	}
	digestValue, present := entry["sha256"]
	if !present || digestValue == nil {
		digestValue = entry["deb_sha256"]
	}
	digest, ok := digestValue.(string)
	if !ok || digest == "" {
		return SelectedAvakot{}, &NotReadyError{
			Message: fmt.Sprintf("avakot manifest %s has no sha256", assetName),
		}
	}
	if _, err := guard.SHA256Hex(digest, fmt.Sprintf("Avakot manifest %s sha256", assetName)); err != nil {
		return SelectedAvakot{}, err
	}
	asset := AvakotAsset{URL: rawURL, SHA256: digest}
	if rawSize, present := entry["size"]; present && rawSize != nil {
		size, err := positiveSizeValue(rawSize, guard.MaxPayloadBytes, fmt.Sprintf("Avakot manifest %s size", assetName))
		if err != nil {
			return SelectedAvakot{}, err
		}
		asset.Size = &size
	}
	return SelectedAvakot{
		Version:        versionRaw,
		Repository:     assetURL.Scheme + "://" + assetURL.Host,
		RepositoryPath: strings.TrimLeft(assetURL.EscapedPath(), "/"),
		Asset:          asset,
	}, nil
}

// ResolveWithAvakot resolves an avakot manifest artifact.
func ResolveWithAvakot(client *Client, artifact *descriptor.AvakotArtifact, request ResolveRequest) (ResolveOutcome, error) {
	repository, err := ValidateManifestEndpoint(artifact.Repository)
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
	assetName := placeholder.SubstitutePlaceholders(artifact.AssetTemplate, map[string]string{"arch": string(request.Architecture)})
	output, err := PrepareOutput(request)
	if err != nil {
		return ResolveOutcome{}, err
	}
	body, err := FetchManifest(client, repository)
	if err != nil {
		return ResolveOutcome{}, err
	}
	selected, err := SelectAvakotAsset(body, assetName, artifact.DownloadHosts, request.RequestedVersion)
	if err != nil {
		var notReady *NotReadyError
		if errors.As(err, &notReady) {
			return NotReady(notReady.Message), nil
		}
		return ResolveOutcome{}, err
	}
	label := fmt.Sprintf("%s_%s_%s.deb", artifact.PackageName, selected.Version, request.Architecture)
	fetched, err := FetchVerified(client, selected.Asset.URL, FetchVerifiedOptions{
		AllowedHosts: artifact.DownloadHosts,
		Label:        label,
		Timeout:      60 * time.Second,
	})
	if err != nil {
		if IsNotFound(err) {
			return NotReady(fmt.Sprintf("avakot asset %s is not available", assetName)), nil
		}
		return ResolveOutcome{}, err
	}
	actual := SHA256Digest(fetched.Bytes)
	if !DigestMatchesHex(selected.Asset.SHA256, actual) {
		return ResolveOutcome{}, &ChecksumMismatchError{
			Message: fmt.Sprintf("%s SHA256 mismatch: expected %s, got %s", label, selected.Asset.SHA256, hex.EncodeToString(actual)),
		}
	}
	size := int64(len(fetched.Bytes))
	if _, err := guard.PositiveSize(size, guard.MaxPayloadBytes, label+" size"); err != nil {
		return ResolveOutcome{}, err
	}
	if selected.Asset.Size != nil && *selected.Asset.Size != size {
		return ResolveOutcome{}, &ChecksumMismatchError{
			Message: fmt.Sprintf("%s size %d does not match manifest size %d", label, size, *selected.Asset.Size),
		}
	}
	var packagePath *string
	if !request.MetadataOnly {
		value := filepath.Join(output.OutputDir, label)
		packagePath = &value
		if err := atomicfile.Write(*packagePath, fetched.Bytes, 0o600); err != nil {
			return ResolveOutcome{}, err
		}
		onDisk, err := os.ReadFile(*packagePath)
		if err != nil {
			return ResolveOutcome{}, err
		}
		onDiskDigest := SHA256Digest(onDisk)
		if !DigestMatchesHex(selected.Asset.SHA256, onDiskDigest) {
			return ResolveOutcome{}, &ChecksumMismatchError{
				Message: fmt.Sprintf("Downloaded .deb SHA256 mismatch after write: got %s", hex.EncodeToString(onDiskDigest)),
			}
		}
	}
	sha, err := guard.SHA256Hex(selected.Asset.SHA256, ".deb SHA256")
	if err != nil {
		return ResolveOutcome{}, err
	}
	md := makeMetadata(
		artifact.PackageName,
		selected.Version,
		request.Architecture,
		selected.RepositoryPath,
		sha,
		size,
		selected.Repository,
		packagePath,
	)
	if err := metadata.WriteMetadata(output.MetadataPath, md); err != nil {
		return ResolveOutcome{}, err
	}
	return Ready(md), nil
}
