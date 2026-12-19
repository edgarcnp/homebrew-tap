package artifact

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/placeholder"
)

// ReleaseAsset is a validated release asset.
type ReleaseAsset struct {
	Name   string
	Digest string
	Size   int64
}

// ReleaseSelection is the release whose tag matches the requested version.
type ReleaseSelection struct {
	Tag     string
	Version string
	Asset   ReleaseAsset
}

func validatedAsset(record ReleaseAssetRecord, present bool) *ReleaseAsset {
	if !present {
		return nil
	}
	if !IsSHA256Digest(record.Digest) {
		return nil
	}
	if record.Size <= 0 || record.Size > guard.MaxPayloadBytes {
		return nil
	}
	digest, err := ParseSHA256Digest(record.Digest)
	if err != nil {
		return nil
	}
	return &ReleaseAsset{Name: record.Name, Digest: digest, Size: record.Size}
}

// IsAppImageAsset reports whether a release asset is an AppImage payload.
func IsAppImageAsset(name string) bool {
	return strings.HasSuffix(name, ".AppImage")
}

// PayloadExtension maps a release asset name to the payload extension.
func PayloadExtension(name string) (string, error) {
	switch {
	case strings.HasSuffix(name, ".deb"):
		return ".deb", nil
	case IsAppImageAsset(name):
		return ".AppImage", nil
	case strings.HasSuffix(name, ".tar.gz"):
		return ".tar.gz", nil
	case strings.HasSuffix(name, ".tar.xz"):
		return ".tar.xz", nil
	case strings.HasSuffix(name, ".tar.zst"):
		return ".tar.zst", nil
	case strings.HasSuffix(name, ".zip"):
		return ".zip", nil
	default:
		return "", fmt.Errorf("Unsupported release asset, not a .deb, .AppImage, tarball or .zip payload: %s", name)
	}
}

// UpdateYMLName names the per-architecture electron-builder update yml.
func UpdateYMLName(architecture arch.Architecture) string {
	if architecture == arch.Arm64 {
		return "latest-linux-arm64.yml"
	}
	return "latest-linux.yml"
}

// SelectRelease picks the release matching the requested version exactly.
func SelectRelease(client *Client, repository, assetNameTemplate, tagPrefix, requestedVersion string, architecture arch.Architecture, token string, allowPrerelease bool) (ReleaseSelection, error) {
	if err := guard.Matches(tagPrefix, guard.SafeReference, "tag prefix"); err != nil {
		return ReleaseSelection{}, err
	}
	if err := guard.Matches(requestedVersion, guard.DebVersion, "requested version"); err != nil {
		return ReleaseSelection{}, err
	}
	if !placeholder.HasPlaceholder(assetNameTemplate) && !strings.HasSuffix(assetNameTemplate, ".zip") {
		return ReleaseSelection{}, fmt.Errorf("assetNameTemplate must contain a placeholder: %s", assetNameTemplate)
	}
	releases, err := FetchReleaseList(client, repository, token)
	if err != nil {
		return ReleaseSelection{}, err
	}
	for _, release := range releases {
		if !IsPublishedRelease(release, allowPrerelease) {
			continue
		}
		tag, ok := ReleaseTag(release)
		if !ok || !strings.HasPrefix(tag, tagPrefix) {
			continue
		}
		rawVersion := strings.TrimPrefix(tag, tagPrefix)
		var version string
		var err error
		if tagPrefix == "v" {
			version = rawVersion
			if err := guard.Matches(version, guard.DebVersion, "release tag version"); err != nil {
				continue
			}
		} else {
			version, err = NormalizeTagVersion(rawVersion)
			if err != nil {
				continue
			}
		}
		if version != requestedVersion {
			continue
		}
		expected := placeholder.SubstitutePlaceholders(assetNameTemplate, map[string]string{
			"version":       version,
			"arch":          string(architecture),
			"appimage_arch": arch.AppImageArch[architecture],
		})
		record, present := ReleaseAssetMap(release)[expected]
		asset := validatedAsset(record, present)
		if asset == nil {
			return ReleaseSelection{}, &NotReadyError{
				Message: fmt.Sprintf("release %s has no %s with a SHA-256 digest", tag, expected),
			}
		}
		return ReleaseSelection{Tag: tag, Version: version, Asset: *asset}, nil
	}
	return ReleaseSelection{}, &NotReadyError{
		Message: fmt.Sprintf("no published release carries %s%s", tagPrefix, requestedVersion),
	}
}

func fetchUpdateYML(client *Client, downloadBase, tag, ymlName string) (string, error) {
	fetched, err := FetchVerified(client, downloadBase+"/"+tag+"/"+ymlName, FetchVerifiedOptions{
		AllowedHosts: guard.GitHubAssetHosts,
		Label:        "Feed fetch",
		HostLabel:    "feed yml",
		Timeout:      30 * time.Second,
		MaxBytes:     MaxYAMLBytes,
	})
	if err != nil {
		return "", err
	}
	return string(fetched.Bytes), nil
}

func resolveAppImageAsset(client *Client, request ResolveRequest, output ResolvedOutput, downloadBase, packageName string, selection ReleaseSelection, size int64) (ResolveOutcome, error) {
	ymlName := UpdateYMLName(request.Architecture)
	ymlBody, err := fetchUpdateYML(client, downloadBase, selection.Tag, ymlName)
	if err != nil {
		if IsNotFound(err) {
			return NotReady(fmt.Sprintf("release %s has no %s", selection.Tag, ymlName)), nil
		}
		return ResolveOutcome{}, err
	}
	yml, err := ParseUpdateYML(ymlBody, selection.Version, selection.Asset.Name)
	if err != nil {
		return ResolveOutcome{}, err
	}
	if yml.Size != size {
		return ResolveOutcome{}, &UpstreamConflictError{
			Message:  fmt.Sprintf("Asset size %d does not match update yml size %d", size, yml.Size),
			Evidence: map[string]string{"reason": "release_asset_size_mismatch"},
		}
	}
	extension, err := PayloadExtension(selection.Asset.Name)
	if err != nil {
		return ResolveOutcome{}, err
	}
	var packagePath *string
	if !request.MetadataOnly {
		value := filepath.Join(output.OutputDir, fmt.Sprintf("%s_%s_%s%s", packageName, selection.Version, request.Architecture, extension))
		packagePath = &value
	}
	md := makeMetadata(
		packageName,
		selection.Version,
		request.Architecture,
		fmt.Sprintf("%s/%s", selection.Tag, selection.Asset.Name),
		selection.Asset.Digest,
		size,
		downloadBase,
		packagePath,
	)
	if packagePath != nil {
		expected := PayloadExpectation{SHA256: selection.Asset.Digest, SHA512: yml.SHA512, Size: &size}
		err := DownloadVerified(client, downloadBase+"/"+md.RepositoryPath, *packagePath, expected, FetchVerifiedOptions{
			AllowedHosts: guard.GitHubAssetHosts,
			Label:        filepath.Base(*packagePath),
		})
		if err != nil {
			if IsNotFound(err) {
				return NotReady(fmt.Sprintf("release asset %s is not available", selection.Asset.Name)), nil
			}
			return ResolveOutcome{}, err
		}
	}
	if err := metadata.WriteMetadata(output.MetadataPath, md); err != nil {
		return ResolveOutcome{}, err
	}
	return Ready(md), nil
}

// ResolveWithGitHubRelease resolves a GitHub release artifact.
func ResolveWithGitHubRelease(client *Client, artifact *descriptor.GitHubReleaseArtifact, request ResolveRequest) (ResolveOutcome, error) {
	repository, err := AssertRepositoryURL(artifact.Repository)
	if err != nil {
		return ResolveOutcome{}, err
	}
	output, err := PrepareOutput(request)
	if err != nil {
		return ResolveOutcome{}, err
	}
	downloadBase, err := GitHubDownloadBase(repository)
	if err != nil {
		return ResolveOutcome{}, err
	}
	if err := guard.PackageName(artifact.PackageName, "package name"); err != nil {
		return ResolveOutcome{}, err
	}
	selection, err := SelectRelease(client, repository, artifact.AssetNameTemplate, artifact.TagPrefix, request.RequestedVersion, request.Architecture, request.Token, request.AllowPrerelease)
	if err != nil {
		var notReady *NotReadyError
		if errors.As(err, &notReady) {
			return NotReady(notReady.Message), nil
		}
		return ResolveOutcome{}, err
	}
	size, err := guard.PositiveSize(selection.Asset.Size, guard.MaxPayloadBytes, selection.Asset.Name+" size")
	if err != nil {
		return ResolveOutcome{}, err
	}
	extension, err := PayloadExtension(selection.Asset.Name)
	if err != nil {
		return ResolveOutcome{}, err
	}
	if extension == ".AppImage" {
		return resolveAppImageAsset(client, request, output, downloadBase, artifact.PackageName, selection, size)
	}
	var packagePath *string
	if !request.MetadataOnly {
		value := filepath.Join(output.OutputDir, fmt.Sprintf("%s_%s_%s%s", artifact.PackageName, selection.Version, request.Architecture, extension))
		packagePath = &value
	}
	md := makeMetadata(
		artifact.PackageName,
		selection.Version,
		request.Architecture,
		fmt.Sprintf("%s/%s", selection.Tag, selection.Asset.Name),
		selection.Asset.Digest,
		size,
		downloadBase,
		packagePath,
	)
	if packagePath != nil {
		expected := PayloadExpectation{SHA256: selection.Asset.Digest, Size: &size}
		err := DownloadVerified(client, downloadBase+"/"+md.RepositoryPath, *packagePath, expected, FetchVerifiedOptions{
			AllowedHosts: guard.GitHubAssetHosts,
			Label:        filepath.Base(*packagePath),
		})
		if err != nil {
			if IsNotFound(err) {
				return NotReady(fmt.Sprintf("release asset %s is not available", selection.Asset.Name)), nil
			}
			return ResolveOutcome{}, err
		}
	}
	if err := metadata.WriteMetadata(output.MetadataPath, md); err != nil {
		return ResolveOutcome{}, err
	}
	return Ready(md), nil
}
