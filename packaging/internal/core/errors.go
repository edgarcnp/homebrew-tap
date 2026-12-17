package core

// DescriptorError is a descriptor or configuration defect: permanent and a
// caller-side problem. The CLI classifies it as DESCRIPTOR_INVALID.
type DescriptorError struct{ Message string }

func (e *DescriptorError) Error() string { return e.Message }

// NotReadyError is a verdict, not a failure: the requested artifact is not
// published yet. The CLI exits 8 and writes no failure fragment.
type NotReadyError struct{ Message string }

func (e *NotReadyError) Error() string { return e.Message }

// HttpStatusError is a non-retryable HTTP response.
type HttpStatusError struct {
	Message string
	Status  int
}

func (e *HttpStatusError) Error() string { return e.Message }

// UpstreamUnavailableError is a transient upstream/transport failure.
type UpstreamUnavailableError struct {
	Message  string
	Evidence map[string]string
}

func (e *UpstreamUnavailableError) Error() string { return e.Message }

// UpstreamConflictError is upstream content contradicting itself.
type UpstreamConflictError struct {
	Message  string
	Evidence map[string]string
}

func (e *UpstreamConflictError) Error() string { return e.Message }

// GuardViolationError is a permanent, deliberate refusal.
type GuardViolationError struct {
	Message  string
	Fragment string
}

func (e *GuardViolationError) Error() string { return e.Message }

// FailureMessage is the failure fragment message when one is set.
func (e *GuardViolationError) FailureMessage() string {
	if e.Fragment != "" {
		return e.Fragment
	}
	return e.Message
}

// ChecksumMismatchError is a permanent digest mismatch.
type ChecksumMismatchError struct{ Message string }

func (e *ChecksumMismatchError) Error() string { return e.Message }

// UpdaterResidualError is a permanent updater endpoint survivor.
type UpdaterResidualError struct{ Message string }

func (e *UpdaterResidualError) Error() string { return e.Message }
