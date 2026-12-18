package artifact

import (
	"fmt"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// ResolveWith dispatches to the resolver for the artifact kind.
func ResolveWith(client *Client, art descriptor.Artifact, request ResolveRequest) (ResolveOutcome, error) {
	switch artifact := art.(type) {
	case *descriptor.GitHubReleaseArtifact:
		if artifact == nil {
			return ResolveOutcome{}, fmt.Errorf("github-release artifact is missing")
		}
		return ResolveWithGitHubRelease(client, artifact, request)
	case *descriptor.JSONAssetArtifact:
		if artifact == nil {
			return ResolveOutcome{}, fmt.Errorf("json-asset artifact is missing")
		}
		return ResolveWithJSONAsset(client, artifact, request)
	case *descriptor.MozillaReleaseArtifact:
		if artifact == nil {
			return ResolveOutcome{}, fmt.Errorf("mozilla-release artifact is missing")
		}
		return ResolveWithMozillaRelease(client, artifact, request)
	case *descriptor.UpdateManifestArtifact:
		if artifact == nil {
			return ResolveOutcome{}, fmt.Errorf("update-manifest artifact is missing")
		}
		return ResolveWithUpdateManifest(client, artifact, request)
	case *descriptor.AvakotArtifact:
		if artifact == nil {
			return ResolveOutcome{}, fmt.Errorf("avakot artifact is missing")
		}
		return ResolveWithAvakot(client, artifact, request)
	default:
		return ResolveOutcome{}, fmt.Errorf("Unsupported artifact kind: %s", descriptor.ArtifactKind(art))
	}
}
