package commands

import (
	"errors"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/release"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

const maxSafeInteger int64 = 9007199254740991

func stringOpt() cli.Option { return cli.Option{Kind: cli.StringOption} }
func boolOpt() cli.Option   { return cli.Option{Kind: cli.BoolOption} }
func multiOpt() cli.Option  { return cli.Option{Kind: cli.StringOption, Multiple: true} }

func repoFor(flags *cli.Flags) (core.Repo, error) {
	explicit, _ := flags.OptStr("repo")
	return core.DiscoverRepo(explicit)
}

func caskToken(d *descriptor.Descriptor) string {
	if d.Kind == descriptor.KindFont && d.Font != nil {
		return d.Font.Cask
	}
	return d.AppImage.Cask
}

func caskFileFor(flags *cli.Flags, repo core.Repo, d *descriptor.Descriptor) string {
	root := repo.Root
	if tap, present := flags.OptStr("tap"); present {
		root = tap
	}
	return filepath.Join(root, "Casks", caskToken(d)+".rb")
}

func parsePositiveInt64(raw string) (int64, bool) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 || value > maxSafeInteger {
		return 0, false
	}
	return value, true
}

func parseNonNegativeInt(raw string) (int, bool) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 || value > maxSafeInteger {
		return 0, false
	}
	return int(value), true
}

var sha256HexAnyCase = regexp.MustCompile("^[0-9a-fA-F]{64}$")

func parseUpstreamSpec(spec string) (core.Architecture, release.UpstreamRecord, error) {
	first := strings.Index(spec, "=")
	if first < 0 {
		return "", release.UpstreamRecord{}, &cli.UsageError{Message: "--upstream must be <arch>=<sha256>=<url>, got \"" + spec + "\""}
	}
	secondRelative := strings.Index(spec[first+1:], "=")
	if secondRelative < 0 {
		return "", release.UpstreamRecord{}, &cli.UsageError{Message: "--upstream must be <arch>=<sha256>=<url>, got \"" + spec + "\""}
	}
	second := first + 1 + secondRelative
	architecture := spec[:first]
	if architecture != "amd64" && architecture != "arm64" {
		return "", release.UpstreamRecord{}, &cli.UsageError{Message: "--upstream arch must be amd64 or arm64, got \"" + architecture + "\""}
	}
	sha256 := spec[first+1 : second]
	if !sha256HexAnyCase.MatchString(sha256) {
		return "", release.UpstreamRecord{}, &cli.UsageError{Message: "--upstream sha256 must be 64 hex characters, got \"" + sha256 + "\""}
	}
	rawURL := spec[second+1:]
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", release.UpstreamRecord{}, &cli.UsageError{Message: "--upstream url is not a URL: \"" + rawURL + "\""}
	}
	if parsed.Scheme != "https" {
		return "", release.UpstreamRecord{}, &cli.UsageError{Message: "--upstream url must be https: \"" + rawURL + "\""}
	}
	return core.Architecture(architecture), release.UpstreamRecord{Sha256: strings.ToLower(sha256), URL: rawURL}, nil
}

func copyEvidence(evidence map[string]string) map[string]string {
	if len(evidence) == 0 {
		return nil
	}
	copied := make(map[string]string, len(evidence))
	for key, value := range evidence {
		copied[key] = value
	}
	return copied
}

// ClassifyFailure maps typed pipeline errors to failure verdicts.
func ClassifyFailure(err error) *cli.FailureVerdict {
	var ciFailure *ci.Failure
	if errors.As(err, &ciFailure) {
		return &cli.FailureVerdict{Code: ciFailure.Code, ExitCode: ciFailure.ExitCode, Evidence: copyEvidence(ciFailure.Evidence)}
	}
	var descriptorErr *core.DescriptorError
	if errors.As(err, &descriptorErr) {
		return &cli.FailureVerdict{Code: report.FailureCode("DESCRIPTOR_INVALID"), ExitCode: 1}
	}
	var unavailable *core.UpstreamUnavailableError
	if errors.As(err, &unavailable) {
		return &cli.FailureVerdict{Code: report.FailureCode("UPSTREAM_UNAVAILABLE"), ExitCode: 3, Evidence: copyEvidence(unavailable.Evidence)}
	}
	var conflict *core.UpstreamConflictError
	if errors.As(err, &conflict) {
		return &cli.FailureVerdict{Code: report.FailureCode("UPSTREAM_CONFLICT"), ExitCode: 7, Evidence: copyEvidence(conflict.Evidence)}
	}
	var guard *core.GuardViolationError
	if errors.As(err, &guard) {
		return &cli.FailureVerdict{Code: report.FailureCode("GUARD_VIOLATION"), ExitCode: 4}
	}
	var checksum *core.ChecksumMismatchError
	if errors.As(err, &checksum) {
		return &cli.FailureVerdict{Code: report.FailureCode("CHECKSUM_MISMATCH"), ExitCode: 5}
	}
	var residual *core.UpdaterResidualError
	if errors.As(err, &residual) {
		return &cli.FailureVerdict{Code: report.FailureCode("UPDATER_RESIDUAL"), ExitCode: 6}
	}
	var artifactMissing *build.ArtifactMissingError
	if errors.As(err, &artifactMissing) {
		return &cli.FailureVerdict{Code: report.FailureCode("ARTIFACT_MISSING"), ExitCode: 1}
	}
	var smokeFailed *build.SmokeFailedError
	if errors.As(err, &smokeFailed) {
		return &cli.FailureVerdict{Code: report.FailureCode("SMOKE_FAILED"), ExitCode: 1}
	}
	var missingPayloadLib *build.MissingPayloadLibError
	if errors.As(err, &missingPayloadLib) {
		return &cli.FailureVerdict{Code: report.FailureCode("MISSING_PAYLOAD_LIB"), ExitCode: 1}
	}
	return nil
}

// Table builds the pure-command CLI table bound to the given output writers.
func Table(stdout, stderr io.Writer) []cli.Command {
	return []cli.Command{
		listAppsCommand(stdout),
		resolveAppCommand(stdout, stderr),
		descriptorCommand(stdout),
		descriptorSchemaCommand(stdout),
		descriptorEnvCommand(stdout),
		resolveCommand(stdout),
		metadataCommand(stdout),
		gateCommand(stdout),
		reportCommand(stdout),
		retryPlanCommand(stdout),
		releasePruneCommand(stdout, stderr),
		releaseCleanupCommand(stdout, stderr),
		releaseNotesCommand(stdout),
		caskCommand(stdout, stderr),
		neutralizeCommand(stderr),
		finalizeCommand(stderr),
		renderDesktopCommand(stdout),
		archCommand(stdout),
		versionCompareCommand(stdout),
		buildCommand(stdout, stderr),
		ciCommand(stdout, stderr),
		checkCommand(stdout, stderr),
	}
}
