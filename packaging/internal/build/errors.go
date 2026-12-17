package build

// ArtifactMissingError is a permanent missing-artifact build failure.
type ArtifactMissingError struct {
	Message  string
	Fragment string
}

func (e *ArtifactMissingError) Error() string { return e.Message }

// FailureMessage is the failure fragment message.
func (e *ArtifactMissingError) FailureMessage() string {
	if e.Fragment != "" {
		return e.Fragment
	}
	return e.Message
}

// SmokeFailedError is a permanent smoke-gate failure.
type SmokeFailedError struct {
	Message  string
	Fragment string
}

func (e *SmokeFailedError) Error() string { return e.Message }

// FailureMessage is the failure fragment message.
func (e *SmokeFailedError) FailureMessage() string {
	if e.Fragment != "" {
		return e.Fragment
	}
	return e.Message
}

// MissingPayloadLibError is a permanent quick-sharun library failure.
type MissingPayloadLibError struct {
	Message  string
	Fragment string
}

func (e *MissingPayloadLibError) Error() string { return e.Message }

// FailureMessage is the failure fragment message.
func (e *MissingPayloadLibError) FailureMessage() string {
	if e.Fragment != "" {
		return e.Fragment
	}
	return e.Message
}

// UpdaterResidualError is a permanent updater endpoint survivor.
type UpdaterResidualError struct{ Message string }

func (e *UpdaterResidualError) Error() string { return e.Message }
