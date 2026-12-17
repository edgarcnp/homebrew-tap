package ci

import (
	"fmt"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

// Failure is a classified CI-side failure with its CLI exit status. The CLI
// failure policy writes it as a report-code fragment when --failure-out is set.
type Failure struct {
	Code     report.FailureCode
	Message  string
	ExitCode int
	Evidence map[string]string
}

func (e *Failure) Error() string { return e.Message }

// FailureMessage is the fragment message for this failure.
func (e *Failure) FailureMessage() string { return e.Message }

func failure(code report.FailureCode, exitCode int, format string, args ...any) *Failure {
	return &Failure{Code: code, Message: fmt.Sprintf(format, args...), ExitCode: exitCode}
}
