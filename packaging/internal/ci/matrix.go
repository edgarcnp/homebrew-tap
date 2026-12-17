package ci

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// BuilderImageName is the pinned builder image repository name.
const BuilderImageName = "fbr-builder-base"

var builderImagePattern = regexp.MustCompile(`^ghcr\.io/([a-z0-9][a-z0-9-]*)/` + BuilderImageName + `:([0-9]{4}\.[0-9]{2}\.[0-9]{2}\.[0-9]+)@sha256:([0-9a-f]{64})$`)

// BuildMatrixEntry is one row of the reusable workflow's build matrix.
type BuildMatrixEntry struct {
	Architecture string `json:"architecture"`
	Runner       string `json:"runner"`
	AppImageArch string `json:"appimage_arch"`
}

// BuildMatrix is the GitHub Actions matrix document.
type BuildMatrix struct {
	Include []BuildMatrixEntry `json:"include"`
}

// BuildPlan is the detect job's builder image and matrix selection.
type BuildPlan struct {
	BuilderImage string
	Matrix       BuildMatrix
	MatrixJSON   string
}

// OutputLines renders the GitHub output projection.
func (p BuildPlan) OutputLines() []string {
	return []string{
		"builder_image=" + p.BuilderImage,
		"matrix=" + p.MatrixJSON,
	}
}

type builderPins struct {
	Image string `json:"image"`
}

// PlanBuild reads the pinned builder image and builds the per-app matrix.
func PlanBuild(repo core.Repo, app string) (BuildPlan, error) {
	loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
	if err != nil {
		return BuildPlan{}, err
	}
	pinsPath := filepath.Join(repo.PackagingDir(), "builder", "pins.json")
	data, err := os.ReadFile(pinsPath)
	if err != nil {
		return BuildPlan{}, failure("DESCRIPTOR_INVALID", 1, "builder image pins are missing or malformed")
	}
	var pins builderPins
	if err := json.Unmarshal(data, &pins); err != nil {
		return BuildPlan{}, failure("DESCRIPTOR_INVALID", 1, "builder image pins are missing or malformed")
	}
	match := builderImagePattern.FindStringSubmatch(pins.Image)
	if match == nil {
		return BuildPlan{}, failure("DESCRIPTOR_INVALID", 1, "builder image pins are missing or malformed")
	}
	if owner := os.Getenv("GITHUB_REPOSITORY_OWNER"); owner != "" && !strings.EqualFold(match[1], owner) {
		return BuildPlan{}, failure("DESCRIPTOR_INVALID", 1, "builder image pins are missing or malformed")
	}
	for _, arch := range loaded.Architectures {
		if arch == "arm64" {
			return BuildPlan{}, failure("DESCRIPTOR_INVALID", 1, "descriptor declares arm64 but the builder image is amd64-only")
		}
	}
	entries := []BuildMatrixEntry{}
	for _, arch := range loaded.Architectures {
		switch arch {
		case "amd64":
			entries = append(entries, BuildMatrixEntry{Architecture: "amd64", Runner: "ubuntu-latest", AppImageArch: "x86_64"})
		case "arm64":
			entries = append(entries, BuildMatrixEntry{Architecture: "arm64", Runner: "ubuntu-26.04-arm", AppImageArch: "aarch64"})
		}
	}
	if len(entries) == 0 {
		return BuildPlan{}, failure("DESCRIPTOR_INVALID", 1, "descriptor declares no supported architectures")
	}
	matrix := BuildMatrix{Include: entries}
	encoded, err := json.Marshal(matrix)
	if err != nil {
		return BuildPlan{}, err
	}
	return BuildPlan{BuilderImage: pins.Image, Matrix: matrix, MatrixJSON: string(encoded)}, nil
}
