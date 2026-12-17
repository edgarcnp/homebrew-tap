package artifact

import (
	"fmt"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// ResolveWith dispatches to the resolver for the artifact kind.
func ResolveWith(client *Client, artifact descriptor.Artifact, request ResolveRequest) (ResolveOutcome, error) {
	switch artifact.Kind {
	case "github-release":
		if artifact.GitHubRelease == nil {
			return ResolveOutcome{}, fmt.Errorf("github-release artifact is missing")
		}
		return ResolveWithGithubRelease(client, artifact.GitHubRelease, request)
	case "json-asset":
		if artifact.JSONAsset == nil {
			return ResolveOutcome{}, fmt.Errorf("json-asset artifact is missing")
		}
		return ResolveWithJSONAsset(client, artifact.JSONAsset, request)
	case "mozilla-release":
		if artifact.MozillaRelease == nil {
			return ResolveOutcome{}, fmt.Errorf("mozilla-release artifact is missing")
		}
		return ResolveWithMozillaRelease(client, artifact.MozillaRelease, request)
	case "update-manifest":
		if artifact.UpdateManifest == nil {
			return ResolveOutcome{}, fmt.Errorf("update-manifest artifact is missing")
		}
		return ResolveWithUpdateManifest(client, artifact.UpdateManifest, request)
	case "avakot":
		if artifact.Avakot == nil {
			return ResolveOutcome{}, fmt.Errorf("avakot artifact is missing")
		}
		return ResolveWithAvakot(client, artifact.Avakot, request)
	default:
		return ResolveOutcome{}, fmt.Errorf("Unsupported artifact kind: %s", artifact.Kind)
	}
}
