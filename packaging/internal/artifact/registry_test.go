package artifact

import (
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func TestResolveWithRejectsMissingArtifact(t *testing.T) {
	if _, err := ResolveWith(nil, nil, ResolveRequest{}); err == nil || !strings.Contains(err.Error(), "Unsupported artifact kind: ") {
		t.Errorf("nil artifact error = %v", err)
	}
	var release *descriptor.GitHubReleaseArtifact
	if _, err := ResolveWith(nil, release, ResolveRequest{}); err == nil || !strings.Contains(err.Error(), "github-release artifact is missing") {
		t.Errorf("nil github-release error = %v", err)
	}
}
