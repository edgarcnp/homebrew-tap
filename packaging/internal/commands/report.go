package commands

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/retry"
)

func containsString(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func failureCodeList() string {
	codes := make([]string, len(report.FailureCodeOrder))
	for index, code := range report.FailureCodeOrder {
		codes[index] = string(code)
	}
	return strings.Join(codes, ", ")
}

func reportCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "report",
		Summary: "Write the machine-readable run record (--app, --phase, --stage, --message, --run-id, --run-attempt, --output, ...)",
		Options: map[string]cli.Option{
			"app":              stringOpt(),
			"phase":            stringOpt(),
			"stage":            stringOpt(),
			"code":             stringOpt(),
			"reason":           stringOpt(),
			"request-id":       stringOpt(),
			"event-id":         stringOpt(),
			"message":          stringOpt(),
			"run-id":           stringOpt(),
			"run-attempt":      stringOpt(),
			"resolved-version": stringOpt(),
			"cask-version":     stringOpt(),
			"evidence":         multiOpt(),
			"output":           stringOpt(),
			"public-output":    stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			input, output, publicOutput, publicPresent, err := parseReportInput(flags)
			if err != nil {
				return err
			}
			record, err := report.BuildReport(input)
			if err != nil {
				return err
			}
			written, err := report.WriteReport(output, record)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s\n", written)
			if publicPresent && publicOutput != "" {
				if _, err := report.WritePublicReport(publicOutput, record); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func parseReportInput(flags *cli.Flags) (report.ReportInput, string, string, bool, error) {
	phase, err := flags.Str("phase")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	if !containsString(report.ReportPhases, phase) {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--phase must be one of " + strings.Join(report.ReportPhases, ", ")}
	}
	stage, err := flags.Str("stage")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	if !containsString(report.ReportStages, stage) {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--stage must be one of " + strings.Join(report.ReportStages, ", ")}
	}
	code, codePresent := flags.OptStr("code")
	if codePresent {
		if _, ok := report.FailureCodes[report.FailureCode(code)]; !ok {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--code must be one of " + failureCodeList()}
		}
	}
	if phase == "failed" && !codePresent {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--phase failed needs --code"}
	}
	if phase != "failed" && codePresent {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--phase " + phase + " carries no --code"}
	}
	reason, reasonPresent := flags.OptStr("reason")
	if reasonPresent && !containsString(report.ReportSkipReasons, reason) {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--reason must be one of " + strings.Join(report.ReportSkipReasons, ", ")}
	}
	if reasonPresent && phase != "skipped" {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--phase " + phase + " carries no --reason"}
	}
	rawRunID, err := flags.Str("run-id")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	runID, ok := parsePositiveInt64(rawRunID)
	if !ok {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--run-id must be a positive run number, got \"" + rawRunID + "\""}
	}
	rawRunAttempt, err := flags.Str("run-attempt")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	runAttempt, ok := parsePositiveInt64(rawRunAttempt)
	if !ok {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--run-attempt must be a positive attempt number, got \"" + rawRunAttempt + "\""}
	}
	optional := func(value string, present bool) *string {
		if !present || value == "" {
			return nil
		}
		copied := value
		return &copied
	}
	requestValue, requestPresent := flags.OptStr("request-id")
	eventValue, eventPresent := flags.OptStr("event-id")
	resolvedValue, resolvedPresent := flags.OptStr("resolved-version")
	caskValue, caskPresent := flags.OptStr("cask-version")
	evidence := map[string]string{}
	for _, spec := range flags.StrList("evidence") {
		separator := strings.Index(spec, "=")
		if separator <= 0 {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--evidence must be key=value, got \"" + spec + "\""}
		}
		key := spec[:separator]
		value := spec[separator+1:]
		if !report.EvidenceKeyPattern.MatchString(key) {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--evidence key must be snake_case, got \"" + key + "\""}
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--evidence value for " + key + " must be a single line"}
		}
		if _, exists := evidence[key]; exists {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "Duplicate --evidence key " + key}
		}
		evidence[key] = value
	}
	output, err := flags.Str("output")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	publicOutput, publicPresent := flags.OptStr("public-output")
	if publicPresent && publicOutput == "" {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--public-output must not be empty"}
	}
	if publicPresent && publicOutput != "" {
		absPublic, _ := filepath.Abs(publicOutput)
		absOutput, _ := filepath.Abs(output)
		if absPublic == absOutput {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--public-output must differ from --output"}
		}
	}
	app, err := flags.Str("app")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	message, err := flags.Str("message")
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	input := report.ReportInput{
		App:             app,
		RunID:           runID,
		RunAttempt:      runAttempt,
		Phase:           phase,
		Stage:           stage,
		Message:         message,
		RequestID:       optional(requestValue, requestPresent),
		EventID:         optional(eventValue, eventPresent),
		ResolvedVersion: optional(resolvedValue, resolvedPresent),
		CaskVersion:     optional(caskValue, caskPresent),
		Evidence:        evidence,
	}
	if codePresent {
		input.Code = report.FailureCode(code)
	}
	if reasonPresent {
		input.Reason = reason
	}
	return input, output, publicOutput, publicPresent, nil
}

func retryPlanCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "retry-plan",
		Summary: "Decide whether a completed run's reports are worth a re-run (--reports-dir, --attempt N, --conclusion S); prints the plan JSON",
		Options: map[string]cli.Option{
			"reports-dir": stringOpt(),
			"attempt":     stringOpt(),
			"conclusion":  stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			rawAttempt, err := flags.Str("attempt")
			if err != nil {
				return err
			}
			attempt, ok := parsePositiveInt64(rawAttempt)
			if !ok {
				return &cli.UsageError{Message: "--attempt must be a positive attempt number, got \"" + rawAttempt + "\""}
			}
			conclusion, err := flags.Str("conclusion")
			if err != nil {
				return err
			}
			if !containsString(retry.RetryConclusions, conclusion) {
				return &cli.UsageError{Message: "--conclusion must be one of " + strings.Join(retry.RetryConclusions, ", ")}
			}
			reportsDir, err := flags.Str("reports-dir")
			if err != nil {
				return err
			}
			plan, err := retry.ReadRetryPlan(reportsDir, attempt, conclusion, nil)
			if err != nil {
				return err
			}
			data, err := orderedjson.MarshalJSONIndent(plan)
			if err != nil {
				return err
			}
			stdout.Write(data)
			return nil
		},
	}
}
