package artifact

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// MaxManifestBytes caps a JSON update manifest document.
const MaxManifestBytes = 1024 * 1024

// ValidateManifestEndpoint normalizes and validates a manifest endpoint URL.
func ValidateManifestEndpoint(repository string) (string, error) {
	parsed, err := core.AssertHTTPSURL(repository, "update manifest endpoint")
	if err != nil {
		return "", err
	}
	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.EscapedPath(), "/"), nil
}

// ManifestAsset is one selected update-manifest asset.
type ManifestAsset struct {
	URL    string
	Sha256 string
	Size   int64
}

// SelectedManifest is a validated manifest selection.
type SelectedManifest struct {
	Version        string
	Repository     string
	RepositoryPath string
	Asset          ManifestAsset
}

// SelectManifestAsset validates a manifest and selects the named asset.
func SelectManifestAsset(body any, assetName string, downloadHosts []string, requestedVersion string) (SelectedManifest, error) {
	record, ok := core.IsRecord(body)
	if !ok {
		return SelectedManifest{}, fmt.Errorf("Update manifest is not an object")
	}
	versionRaw, ok := record["version"].(string)
	if !ok || !core.DebVersion.MatchString(versionRaw) {
		return SelectedManifest{}, fmt.Errorf("Update manifest has no sane version: %s", jsString(record["version"]))
	}
	if versionRaw != requestedVersion {
		return SelectedManifest{}, &core.NotReadyError{
			Message: fmt.Sprintf("update manifest publishes %s; requested %s", versionRaw, requestedVersion),
		}
	}
	metadata, ok := core.IsRecord(record["metadata"])
	if !ok {
		return SelectedManifest{}, fmt.Errorf("Update manifest has no metadata object")
	}
	files, ok := core.IsRecord(metadata["files"])
	if !ok {
		return SelectedManifest{}, fmt.Errorf("Update manifest has no metadata.files map")
	}
	entry, ok := core.IsRecord(files[assetName])
	if !ok {
		return SelectedManifest{}, &core.NotReadyError{
			Message: fmt.Sprintf("update manifest has no entry for %s", assetName),
		}
	}
	rawURL, ok := entry["url"].(string)
	if !ok || rawURL == "" {
		return SelectedManifest{}, &core.NotReadyError{
			Message: fmt.Sprintf("update manifest %s has no url", assetName),
		}
	}
	assetURL, err := core.AssertHTTPSURL(rawURL, fmt.Sprintf("Update manifest %s url", assetName))
	if err != nil {
		return SelectedManifest{}, err
	}
	if err := core.HostAllowed(assetURL, downloadHosts, "update manifest asset"); err != nil {
		return SelectedManifest{}, err
	}
	carriesVersion := false
	for _, segment := range strings.Split(assetURL.Path, "/") {
		if segment == versionRaw {
			carriesVersion = true
			break
		}
	}
	if !carriesVersion {
		return SelectedManifest{}, fmt.Errorf("Update manifest %s url does not carry version %s: %s", assetName, versionRaw, rawURL)
	}
	sha256Raw, ok := entry["sha256"].(string)
	if !ok || sha256Raw == "" {
		return SelectedManifest{}, &core.NotReadyError{
			Message: fmt.Sprintf("update manifest %s has no sha256", assetName),
		}
	}
	if _, err := core.Sha256Hex(sha256Raw, fmt.Sprintf("Update manifest %s sha256", assetName)); err != nil {
		return SelectedManifest{}, err
	}
	if _, present := entry["size"]; !present {
		return SelectedManifest{}, &core.NotReadyError{
			Message: fmt.Sprintf("update manifest %s has no size", assetName),
		}
	}
	size, err := positiveSizeValue(entry["size"], core.MaxPayloadBytes, fmt.Sprintf("Update manifest %s size", assetName))
	if err != nil {
		return SelectedManifest{}, err
	}
	return SelectedManifest{
		Version:        versionRaw,
		Repository:     assetURL.Scheme + "://" + assetURL.Host,
		RepositoryPath: strings.TrimLeft(assetURL.EscapedPath(), "/"),
		Asset: ManifestAsset{
			URL:    rawURL,
			Sha256: sha256Raw,
			Size:   size,
		},
	}, nil
}

// FetchManifest fetches and parses a pinned JSON manifest.
func FetchManifest(client *Client, repository string) (any, error) {
	parsed, err := url.Parse(repository)
	if err != nil {
		return nil, err
	}
	fetched, err := FetchVerified(client, repository, FetchVerifiedOptions{
		AllowedHosts: []string{parsed.Hostname()},
		Label:        "Update manifest",
		HostLabel:    "manifest",
		Timeout:      30 * time.Second,
		MaxBytes:     MaxManifestBytes,
	})
	if err != nil {
		return nil, err
	}
	return parseJSONBytes(fetched.Bytes)
}

// ResolveWithUpdateManifest resolves an update-manifest artifact.
func ResolveWithUpdateManifest(client *Client, artifact *descriptor.UpdateManifestArtifact, request ResolveRequest) (ResolveOutcome, error) {
	repository, err := ValidateManifestEndpoint(artifact.Repository)
	if err != nil {
		return ResolveOutcome{}, err
	}
	if len(artifact.DownloadHosts) == 0 {
		return ResolveOutcome{}, fmt.Errorf("downloadHosts must not be empty")
	}
	for _, host := range artifact.DownloadHosts {
		if err := core.SafeName(host, "download host"); err != nil {
			return ResolveOutcome{}, err
		}
	}
	if err := core.PackageName(artifact.PackageName, "package name"); err != nil {
		return ResolveOutcome{}, err
	}
	if !strings.Contains(artifact.AssetTemplate, "{arch}") {
		return ResolveOutcome{}, fmt.Errorf("update-manifest artifact requires an assetTemplate containing {arch}")
	}
	assetName := core.SubstitutePlaceholders(artifact.AssetTemplate, map[string]string{"arch": string(request.Architecture)})
	output, err := PrepareOutput(request)
	if err != nil {
		return ResolveOutcome{}, err
	}
	body, err := FetchManifest(client, repository)
	if err != nil {
		return ResolveOutcome{}, err
	}
	selected, err := SelectManifestAsset(body, assetName, artifact.DownloadHosts, request.RequestedVersion)
	if err != nil {
		var notReady *core.NotReadyError
		if errors.As(err, &notReady) {
			return NotReady(notReady.Message), nil
		}
		return ResolveOutcome{}, err
	}
	var packagePath *string
	if !request.MetadataOnly {
		value := filepath.Join(output.OutputDir, fmt.Sprintf("%s_%s_%s.deb", artifact.PackageName, selected.Version, request.Architecture))
		packagePath = &value
	}
	metadata := makeMetadata(
		artifact.PackageName,
		selected.Version,
		request.Architecture,
		selected.RepositoryPath,
		selected.Asset.Sha256,
		selected.Asset.Size,
		selected.Repository,
		packagePath,
	)
	if packagePath != nil {
		size := selected.Asset.Size
		err := DownloadVerified(client, selected.Asset.URL, *packagePath, PayloadExpectation{Sha256: selected.Asset.Sha256, Size: &size}, FetchVerifiedOptions{
			AllowedHosts: artifact.DownloadHosts,
			Label:        filepath.Base(*packagePath),
		})
		if err != nil {
			if IsNotFound(err) {
				return NotReady(fmt.Sprintf("update manifest asset %s is not available", assetName)), nil
			}
			return ResolveOutcome{}, err
		}
	}
	if err := core.WriteMetadata(output.MetadataPath, metadata); err != nil {
		return ResolveOutcome{}, err
	}
	return Ready(metadata), nil
}
