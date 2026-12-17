package commands

import (
	"errors"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

// ClassifyFailure maps typed pipeline errors to failure verdicts.
func ClassifyFailure(err error) *cli.FailureVerdict {
	var ciFailure *ci.Failure
	if errors.As(err, &ciFailure) {
		return &cli.FailureVerdict{Code: string(ciFailure.Code), ExitCode: ciFailure.ExitCode, Evidence: copyEvidence(ciFailure.Evidence)}
	}
	var descriptorErr *descriptor.DescriptorError
	if errors.As(err, &descriptorErr) {
		return &cli.FailureVerdict{Code: "DESCRIPTOR_INVALID", ExitCode: 1}
	}
	var notReady *artifact.NotReadyError
	if errors.As(err, &notReady) {
		return &cli.FailureVerdict{ExitCode: 8}
	}
	var unavailable *artifact.UpstreamUnavailableError
	if errors.As(err, &unavailable) {
		return &cli.FailureVerdict{Code: "UPSTREAM_UNAVAILABLE", ExitCode: 3, Evidence: copyEvidence(unavailable.Evidence)}
	}
	var conflict *artifact.UpstreamConflictError
	if errors.As(err, &conflict) {
		return &cli.FailureVerdict{Code: "UPSTREAM_CONFLICT", ExitCode: 7, Evidence: copyEvidence(conflict.Evidence)}
	}
	var guard *guard.GuardViolationError
	if errors.As(err, &guard) {
		return &cli.FailureVerdict{Code: "GUARD_VIOLATION", ExitCode: 4}
	}
	var checksum *artifact.ChecksumMismatchError
	if errors.As(err, &checksum) {
		return &cli.FailureVerdict{Code: "CHECKSUM_MISMATCH", ExitCode: 5}
	}
	var residual *build.UpdaterResidualError
	if errors.As(err, &residual) {
		return &cli.FailureVerdict{Code: "UPDATER_RESIDUAL", ExitCode: 6}
	}
	var artifactMissing *build.ArtifactMissingError
	if errors.As(err, &artifactMissing) {
		return &cli.FailureVerdict{Code: "ARTIFACT_MISSING", ExitCode: 1}
	}
	var smokeFailed *build.SmokeFailedError
	if errors.As(err, &smokeFailed) {
		return &cli.FailureVerdict{Code: "SMOKE_FAILED", ExitCode: 1}
	}
	var missingPayloadLib *build.MissingPayloadLibError
	if errors.As(err, &missingPayloadLib) {
		return &cli.FailureVerdict{Code: "MISSING_PAYLOAD_LIB", ExitCode: 1}
	}
	return nil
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

func failureMessage(err error) string {
	message := err.Error()
	var messenger interface{ FailureMessage() string }
	if errors.As(err, &messenger) {
		message = messenger.FailureMessage()
	}
	return message
}

func writeFailureFragment(path string, err error, verdict *cli.FailureVerdict) error {
	_, writeErr := report.WriteFailureFragment(path, report.FailureFragment{
		Code:     report.FailureCode(verdict.Code),
		Message:  failureMessage(err),
		Evidence: verdict.Evidence,
	})
	return writeErr
}

// NewFailurePolicy returns the CLI failure policy used by the tapbuild binary.
func NewFailurePolicy() *cli.FailurePolicy {
	return &cli.FailurePolicy{Classify: ClassifyFailure, WriteFragment: writeFailureFragment}
}
