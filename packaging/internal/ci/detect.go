package ci

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/gate"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

// DetectOptions is the detect job's input.
type DetectOptions struct {
	Repo             repo.Repo
	App              string
	TapDir           string
	SourceDir        string
	RequestedVersion string
	ForceBuild       bool
	Repository       string
	Token            string
}

// ReleaseLookup reports whether the tap release for a tag exists.
type ReleaseLookup func(ctx context.Context, tag string) (bool, error)

// CaskRefresh re-reads the cask after refreshing the tap checkout.
type CaskRefresh func(ctx context.Context, tapDir, caskToken string) (version string, refreshed bool, err error)

// DetectDeps injects the detect job's external effects for tests.
type DetectDeps struct {
	Resolve       func(loaded *descriptor.AppImageDescriptor, request artifact.ResolveRequest) (artifact.ResolveOutcome, error)
	ReleaseExists ReleaseLookup
	RefreshCask   CaskRefresh
}

// DetectResult is the detect job's output projection.
type DetectResult struct {
	UpstreamSHA256Amd64 string
	UpstreamSHA256Arm64 string
	UpstreamURLAmd64    string
	UpstreamURLArm64    string
	Version             string
	RequestedVersion    string
	CaskVersion         string
	Action              string
	Reason              string
	NotReady            bool
	Skipped             bool
	RepairCask          bool
}

func rejectUnsafeOutput(field, value string) error {
	if strings.ContainsAny(value, "\r\n\x00") {
		return failure("GUARD_VIOLATION", 1, "%s contains a line break or NUL", field)
	}
	return nil
}

// OutputLines renders the GitHub output projection in the workflow's order.
// Every value is validated as a single line so untrusted metadata cannot
// inject extra GITHUB_OUTPUT entries.
func (r DetectResult) OutputLines() ([]string, error) {
	fields := []struct {
		name  string
		value string
	}{
		{"upstream_sha256_amd64", r.UpstreamSHA256Amd64},
		{"upstream_sha256_arm64", r.UpstreamSHA256Arm64},
		{"upstream_url_amd64", r.UpstreamURLAmd64},
		{"upstream_url_arm64", r.UpstreamURLArm64},
		{"version", r.Version},
		{"requested_version", r.RequestedVersion},
		{"cask_version", r.CaskVersion},
		{"action", r.Action},
		{"reason", r.Reason},
		{"not_ready", strconv.FormatBool(r.NotReady)},
		{"skipped", strconv.FormatBool(r.Skipped)},
		{"repair_cask", strconv.FormatBool(r.RepairCask)},
	}
	lines := make([]string, 0, len(fields))
	for _, field := range fields {
		if err := rejectUnsafeOutput(field.name, field.value); err != nil {
			return nil, err
		}
		lines = append(lines, field.name+"="+field.value)
	}
	return lines, nil
}

var tagSafeVersion = regexp.MustCompile("^[0-9A-Za-z.+-]+$")

// Detect resolves metadata for each architecture, checks release existence and
// applies the cask gate.
func Detect(ctx context.Context, opts DetectOptions, deps DetectDeps) (DetectResult, error) {
	if opts.Repo.Root == "" {
		return DetectResult{}, fmt.Errorf("repository root is empty")
	}
	if opts.TapDir == "" {
		opts.TapDir = opts.Repo.Root
	}
	if opts.SourceDir == "" {
		opts.SourceDir = "."
	}
	loaded, err := descriptor.LoadAppImageDescriptor(opts.Repo, opts.App)
	if err != nil {
		return DetectResult{}, err
	}
	caskPath := filepath.Join(opts.TapDir, "Casks", loaded.Cask+".rb")
	state, err := cask.ReadCaskFile(caskPath)
	if err != nil {
		return DetectResult{}, err
	}
	caskVersion := state.Version
	requested := opts.RequestedVersion
	if requested == "" {
		requested = caskVersion
	}
	if requested == "" {
		return DetectResult{}, fmt.Errorf("no requested version and no cask pin")
	}
	if err := rejectUnsafeOutput("requested_version", requested); err != nil {
		return DetectResult{}, err
	}

	token := opts.Token
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	repository := opts.Repository
	if repository == "" {
		repository = os.Getenv("GITHUB_REPOSITORY")
	}
	if deps.Resolve == nil {
		deps.Resolve = func(app *descriptor.AppImageDescriptor, request artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.ResolveWith(artifact.NewClient(), app.Artifact, request)
		}
	}
	if deps.ReleaseExists == nil {
		repoSlug := repository
		deps.ReleaseExists = func(ctx context.Context, tag string) (bool, error) {
			if repoSlug == "" {
				return false, fmt.Errorf("GITHUB_REPOSITORY is not set")
			}
			return defaultReleaseExists(ctx, repoSlug, tag)
		}
	}
	if deps.RefreshCask == nil {
		deps.RefreshCask = defaultRefreshCask
	}

	result := DetectResult{RequestedVersion: requested, CaskVersion: caskVersion}
	outputDir := filepath.Join(opts.SourceDir, "upstream")
	version := ""
	upstreamSHA256 := map[string]string{}
	upstreamURL := map[string]string{}
	for _, architecture := range loaded.Architectures {
		if architecture != "amd64" && architecture != "arm64" {
			return DetectResult{}, failure("DESCRIPTOR_INVALID", 1, "descriptor declares an unsupported architecture")
		}
		metadataPath := filepath.Join(outputDir, "metadata-"+architecture+".json")
		request := artifact.ResolveRequest{
			Architecture:     arch.Architecture(architecture),
			RequestedVersion: requested,
			AllowPrerelease:  false,
			OutputDir:        outputDir,
			MetadataPath:     metadataPath,
			MetadataOnly:     true,
			Token:            token,
			RepoRoot:         opts.Repo.Root,
		}
		outcome, resolveErr := deps.Resolve(loaded, request)
		if resolveErr != nil {
			var notReadyErr *artifact.NotReadyError
			if errors.As(resolveErr, &notReadyErr) {
				result.NotReady = true
				break
			}
			var usageErr interface{ Usage() bool }
			if errors.As(resolveErr, &usageErr) && usageErr.Usage() {
				return DetectResult{}, failure("USAGE", 2, "tapbuild resolve rejected its inputs")
			}
			return DetectResult{}, resolveErr
		}
		if outcome.Status == artifact.StatusNotReady {
			result.NotReady = true
			break
		}
		doc := outcome.Metadata
		if doc.Version == "" {
			read, readErr := metadata.ReadMetadata(metadataPath)
			if readErr != nil {
				return DetectResult{}, readErr
			}
			doc = read
		}
		if doc.Version != requested {
			return DetectResult{}, failure("UPSTREAM_CONFLICT", 1, "resolved version does not match the requested version")
		}
		if version == "" {
			version = doc.Version
		} else if version != doc.Version {
			return DetectResult{}, failure("UPSTREAM_CONFLICT", 1, "upstream serves a different version per architecture")
		}
		upstreamSHA256[architecture] = doc.SHA256
		upstreamURL[architecture] = metadata.MetadataURL(doc)
	}
	if result.NotReady {
		version = ""
	} else {
		result.UpstreamSHA256Amd64 = upstreamSHA256["amd64"]
		result.UpstreamSHA256Arm64 = upstreamSHA256["arm64"]
		result.UpstreamURLAmd64 = upstreamURL["amd64"]
		result.UpstreamURLArm64 = upstreamURL["arm64"]
	}
	if version != "" && !tagSafeVersion.MatchString(version) {
		return DetectResult{}, failure("GUARD_VIOLATION", 1, "requested version is not tag-safe")
	}
	releaseExists := false
	if version != "" {
		exists, lookupErr := deps.ReleaseExists(ctx, loaded.TagPrefix+version)
		if lookupErr != nil {
			return DetectResult{}, failure("UPSTREAM_UNAVAILABLE", 1, "could not determine whether release %s%s exists", loaded.TagPrefix, version)
		}
		releaseExists = exists
	}
	if releaseExists && version != "" && caskVersion != version {
		refreshedVersion, refreshed, refreshErr := deps.RefreshCask(ctx, opts.TapDir, loaded.Cask)
		if refreshErr != nil {
			return DetectResult{}, refreshErr
		}
		if refreshed {
			caskVersion = refreshedVersion
			result.CaskVersion = caskVersion
		}
	}
	result.Version = version
	var artifactVersion *string
	if version != "" {
		artifactVersion = &version
	}
	decision := gate.PlanGate(gate.GateInput{
		CaskVersion:      caskVersion,
		RequestedVersion: requested,
		ArtifactVersion:  artifactVersion,
		ReleaseExists:    releaseExists,
		Force:            opts.ForceBuild,
	})
	result.Action = string(decision.Action)
	result.Reason = decision.Reason
	result.NotReady = decision.ReasonCode == "not-ready"
	result.Skipped = decision.Action == gate.ActionSkip
	result.RepairCask = decision.Action == gate.ActionRepairCask
	if _, err := result.OutputLines(); err != nil {
		return DetectResult{}, err
	}
	return result, nil
}

func defaultReleaseExists(ctx context.Context, repository, tag string) (bool, error) {
	cmd := exec.CommandContext(ctx, "gh", "api", "--include", "repos/"+repository+"/releases/tags/"+tag)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	_ = cmd.Run()
	line := stdout.String()
	if index := strings.IndexByte(line, '\n'); index >= 0 {
		line = line[:index]
	}
	line = strings.TrimSpace(line)
	switch {
	case strings.Contains(line, " 200 "):
		return true, nil
	case strings.Contains(line, " 404 "):
		return false, nil
	default:
		return false, fmt.Errorf("unexpected release lookup response")
	}
}

func defaultRefreshCask(ctx context.Context, tapDir, caskToken string) (string, bool, error) {
	fetch := exec.CommandContext(ctx, "git", "-C", tapDir, "fetch", "--quiet", "origin", "main")
	fetch.Stdout = io.Discard
	fetch.Stderr = io.Discard
	if err := fetch.Run(); err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		return "", false, fmt.Errorf("refreshing the cask from origin/main failed: %w", err)
	}
	show := exec.CommandContext(ctx, "git", "-C", tapDir, "show", "FETCH_HEAD:Casks/"+caskToken+".rb")
	var stdout bytes.Buffer
	show.Stdout = &stdout
	show.Stderr = io.Discard
	if err := show.Run(); err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		return "", false, fmt.Errorf("reading the refreshed cask from origin/main failed: %w", err)
	}
	state, err := cask.ReadCask(stdout.String())
	if err != nil {
		return "", false, err
	}
	return state.Version, true, nil
}
