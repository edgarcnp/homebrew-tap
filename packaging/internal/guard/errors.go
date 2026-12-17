package guard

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
