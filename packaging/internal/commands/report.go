package commands

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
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

func requireDistinctOutputPaths(output, publicOutput string) error {
	absOutput, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	absPublic, err := filepath.Abs(publicOutput)
	if err != nil {
		return err
	}
	if absOutput == absPublic {
		return &cli.UsageError{Message: "--public-output must differ from --output"}
	}
	return nil
}

func failureCodeList() string {
	codes := make([]string, len(report.FailureCodeOrder))
	for index, code := range report.FailureCodeOrder {
		codes[index] = string(code)
	}
	return strings.Join(codes, ", ")
}

type reportOptions struct {
	App             *string  `cli:"app"`
	Phase           *string  `cli:"phase"`
	Stage           *string  `cli:"stage"`
	Code            *string  `cli:"code"`
	Reason          *string  `cli:"reason"`
	RequestID       *string  `cli:"request-id"`
	EventID         *string  `cli:"event-id"`
	Message         *string  `cli:"message"`
	RunID           *string  `cli:"run-id"`
	RunAttempt      *string  `cli:"run-attempt"`
	ResolvedVersion *string  `cli:"resolved-version"`
	CaskVersion     *string  `cli:"cask-version"`
	Evidence        []string `cli:"evidence"`
	Output          *string  `cli:"output"`
	PublicOutput    *string  `cli:"public-output"`
}

func reportCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[reportOptions](cli.Definition[reportOptions]{
		Name:    "report",
		Summary: "Write the machine-readable run record (--app, --phase, --stage, --message, --run-id, --run-attempt, --output, ...)",
		Run: func(options *reportOptions, _ cli.Context) error {
			input, output, publicOutput, publicPresent, err := parseReportInput(options)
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
	})
}

func parseReportInput(options *reportOptions) (report.ReportInput, string, string, bool, error) {
	phase, err := cli.Require("phase", options.Phase)
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	if !containsString(report.ReportPhases, phase) {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--phase must be one of " + strings.Join(report.ReportPhases, ", ")}
	}
	stage, err := cli.Require("stage", options.Stage)
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	if !containsString(report.ReportStages, stage) {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--stage must be one of " + strings.Join(report.ReportStages, ", ")}
	}
	codePresent := options.Code != nil
	code := ""
	if codePresent {
		code = *options.Code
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
	reasonPresent := options.Reason != nil
	reason := ""
	if reasonPresent {
		reason = *options.Reason
		if !containsString(report.ReportSkipReasons, reason) {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--reason must be one of " + strings.Join(report.ReportSkipReasons, ", ")}
		}
	}
	if reasonPresent && phase != "skipped" {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--phase " + phase + " carries no --reason"}
	}
	rawRunID, err := cli.Require("run-id", options.RunID)
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	runID, ok := parsePositiveInt64(rawRunID)
	if !ok {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--run-id must be a positive run number, got \"" + rawRunID + "\""}
	}
	rawRunAttempt, err := cli.Require("run-attempt", options.RunAttempt)
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	runAttempt, ok := parsePositiveInt64(rawRunAttempt)
	if !ok {
		return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--run-attempt must be a positive attempt number, got \"" + rawRunAttempt + "\""}
	}
	optional := func(value *string) *string {
		if value == nil || *value == "" {
			return nil
		}
		copied := *value
		return &copied
	}
	evidence := map[string]string{}
	for _, spec := range options.Evidence {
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
	output, err := cli.Require("output", options.Output)
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	publicOutput := ""
	publicPresent := options.PublicOutput != nil
	if publicPresent {
		publicOutput = *options.PublicOutput
		if publicOutput == "" {
			return report.ReportInput{}, "", "", false, &cli.UsageError{Message: "--public-output must not be empty"}
		}
		if err := requireDistinctOutputPaths(output, publicOutput); err != nil {
			return report.ReportInput{}, "", "", false, err
		}
	}
	app, err := cli.Require("app", options.App)
	if err != nil {
		return report.ReportInput{}, "", "", false, err
	}
	message, err := cli.Require("message", options.Message)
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
		RequestID:       optional(options.RequestID),
		EventID:         optional(options.EventID),
		ResolvedVersion: optional(options.ResolvedVersion),
		CaskVersion:     optional(options.CaskVersion),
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

type retryPlanOptions struct {
	ReportsDir *string `cli:"reports-dir"`
	Attempt    *string `cli:"attempt"`
	Conclusion *string `cli:"conclusion"`
}

func retryPlanCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[retryPlanOptions](cli.Definition[retryPlanOptions]{
		Name:    "retry-plan",
		Summary: "Decide whether a completed run's reports are worth a re-run (--reports-dir, --attempt N, --conclusion S); prints the plan JSON",
		Run: func(options *retryPlanOptions, _ cli.Context) error {
			rawAttempt, err := cli.Require("attempt", options.Attempt)
			if err != nil {
				return err
			}
			attempt, ok := parsePositiveInt64(rawAttempt)
			if !ok {
				return &cli.UsageError{Message: "--attempt must be a positive attempt number, got \"" + rawAttempt + "\""}
			}
			conclusion, err := cli.Require("conclusion", options.Conclusion)
			if err != nil {
				return err
			}
			if !containsString(retry.RetryConclusions, conclusion) {
				return &cli.UsageError{Message: "--conclusion must be one of " + strings.Join(retry.RetryConclusions, ", ")}
			}
			reportsDir, err := cli.Require("reports-dir", options.ReportsDir)
			if err != nil {
				return err
			}
			plan, err := retry.ReadRetryPlan(reportsDir, attempt, conclusion, nil)
			if err != nil {
				return err
			}
			data, err := jscompat.MarshalIndent(plan)
			if err != nil {
				return err
			}
			stdout.Write(data)
			return nil
		},
	})
}
