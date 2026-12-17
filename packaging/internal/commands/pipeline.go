package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jsonx"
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
			phase, err := flags.Str("phase")
			if err != nil {
				return err
			}
			if !containsString(report.ReportPhases, phase) {
				return &cli.UsageError{Message: "--phase must be one of " + strings.Join(report.ReportPhases, ", ")}
			}
			stage, err := flags.Str("stage")
			if err != nil {
				return err
			}
			if !containsString(report.ReportStages, stage) {
				return &cli.UsageError{Message: "--stage must be one of " + strings.Join(report.ReportStages, ", ")}
			}
			code, codePresent := flags.OptStr("code")
			if codePresent {
				if _, ok := report.FailureCodes[report.FailureCode(code)]; !ok {
					return &cli.UsageError{Message: "--code must be one of " + failureCodeList()}
				}
			}
			if phase == "failed" && !codePresent {
				return &cli.UsageError{Message: "--phase failed needs --code"}
			}
			if phase != "failed" && codePresent {
				return &cli.UsageError{Message: "--phase " + phase + " carries no --code"}
			}
			reason, reasonPresent := flags.OptStr("reason")
			if reasonPresent && !containsString(report.ReportSkipReasons, reason) {
				return &cli.UsageError{Message: "--reason must be one of " + strings.Join(report.ReportSkipReasons, ", ")}
			}
			if reasonPresent && phase != "skipped" {
				return &cli.UsageError{Message: "--phase " + phase + " carries no --reason"}
			}
			rawRunID, err := flags.Str("run-id")
			if err != nil {
				return err
			}
			runID, ok := parsePositiveInt64(rawRunID)
			if !ok {
				return &cli.UsageError{Message: "--run-id must be a positive run number, got \"" + rawRunID + "\""}
			}
			rawRunAttempt, err := flags.Str("run-attempt")
			if err != nil {
				return err
			}
			runAttempt, ok := parsePositiveInt64(rawRunAttempt)
			if !ok {
				return &cli.UsageError{Message: "--run-attempt must be a positive attempt number, got \"" + rawRunAttempt + "\""}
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
					return &cli.UsageError{Message: "--evidence must be key=value, got \"" + spec + "\""}
				}
				key := spec[:separator]
				value := spec[separator+1:]
				if !report.EvidenceKeyPattern.MatchString(key) {
					return &cli.UsageError{Message: "--evidence key must be snake_case, got \"" + key + "\""}
				}
				if strings.ContainsAny(value, "\r\n\x00") {
					return &cli.UsageError{Message: "--evidence value for " + key + " must be a single line"}
				}
				if _, exists := evidence[key]; exists {
					return &cli.UsageError{Message: "Duplicate --evidence key " + key}
				}
				evidence[key] = value
			}
			output, err := flags.Str("output")
			if err != nil {
				return err
			}
			publicOutput, publicPresent := flags.OptStr("public-output")
			if publicPresent && publicOutput != "" {
				absPublic, _ := filepath.Abs(publicOutput)
				absOutput, _ := filepath.Abs(output)
				if absPublic == absOutput {
					return &cli.UsageError{Message: "--public-output must differ from --output"}
				}
			}
			app, err := flags.Str("app")
			if err != nil {
				return err
			}
			message, err := flags.Str("message")
			if err != nil {
				return err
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
			data, err := jsonx.MarshalJSONIndent(plan)
			if err != nil {
				return err
			}
			stdout.Write(data)
			return nil
		},
	}
}

func reportCaskProblems(stderr io.Writer, d *descriptor.Descriptor, file string) (int, error) {
	if _, err := os.Stat(file); err != nil {
		fmt.Fprintf(stderr, "[ERROR] missing cask %s\n", file)
		return 1, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	problems := cask.CheckCask(d, string(data))
	for _, problem := range problems {
		fmt.Fprintf(stderr, "[ERROR] %s: %s\n", caskToken(d), problem)
	}
	return len(problems), nil
}

func caskCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "cask",
		Summary: "read | set-version | check a cask (--action, [--app], [--tap])",
		Options: map[string]cli.Option{
			"action":        stringOpt(),
			"app":           stringOpt(),
			"tap":           stringOpt(),
			"version":       stringOpt(),
			"sha256":        stringOpt(),
			"sha256-x86-64": stringOpt(),
			"sha256-arm-64": stringOpt(),
			"repo":          stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			action := "read"
			if value, present := flags.OptStr("action"); present {
				action = value
			}
			switch action {
			case "read":
				repo, err := repoFor(flags)
				if err != nil {
					return err
				}
				app, err := flags.Str("app")
				if err != nil {
					return err
				}
				loaded, err := descriptor.LoadDescriptor(repo, app)
				if err != nil {
					return err
				}
				state, err := cask.ReadCaskFile(caskFileFor(flags, repo, loaded))
				if err != nil {
					return err
				}
				encoded, err := json.Marshal(state)
				if err != nil {
					return err
				}
				fmt.Fprintf(stdout, "%s\n", encoded)
				return nil
			case "check":
				repo, err := repoFor(flags)
				if err != nil {
					return err
				}
				if _, present := flags.OptStr("app"); !present {
					total := 0
					for _, app := range descriptor.ListApps(repo, "") {
						loaded, err := descriptor.LoadDescriptor(repo, app)
						if err != nil {
							return err
						}
						count, err := reportCaskProblems(stderr, loaded, caskFileFor(flags, repo, loaded))
						if err != nil {
							return err
						}
						total += count
					}
					if total > 0 {
						return &cli.ReportedError{Code: 1}
					}
					return nil
				}
				app, err := flags.Str("app")
				if err != nil {
					return err
				}
				loaded, err := descriptor.LoadDescriptor(repo, app)
				if err != nil {
					return err
				}
				count, err := reportCaskProblems(stderr, loaded, caskFileFor(flags, repo, loaded))
				if err != nil {
					return err
				}
				if count > 0 {
					return &cli.ReportedError{Code: 1}
				}
				return nil
			case "set-version":
				repo, err := repoFor(flags)
				if err != nil {
					return err
				}
				app, err := flags.Str("app")
				if err != nil {
					return err
				}
				loaded, err := descriptor.LoadDescriptor(repo, app)
				if err != nil {
					return err
				}
				file := caskFileFor(flags, repo, loaded)
				version, err := flags.Str("version")
				if err != nil {
					return err
				}
				if loaded.Kind == descriptor.KindFont {
					font := loaded.Font
					for _, flag := range []string{"sha256-x86-64", "sha256-arm-64"} {
						if _, present := flags.OptStr(flag); present {
							return &cli.UsageError{Message: "--" + flag + " is unexpected for the arch-independent " + font.ID}
						}
					}
					hash, err := flags.Str("sha256")
					if err != nil {
						return err
					}
					if err := cask.WriteCask(file, cask.State{Kind: "font", Version: version, FontSha256: hash}); err != nil {
						return err
					}
					fmt.Fprintf(stdout, "%s\n", file)
					return nil
				}
				appImage := loaded.AppImage
				if _, present := flags.OptStr("sha256"); present {
					return &cli.UsageError{Message: "--sha256 is unexpected for the per-architecture " + appImage.ID}
				}
				sha256 := map[arch.Architecture]string{}
				for _, entry := range []struct {
					architecture string
					flag         string
				}{{"amd64", "sha256-x86-64"}, {"arm64", "sha256-arm-64"}} {
					value, present := flags.OptStr(entry.flag)
					shipped := containsString(appImage.Architectures, entry.architecture)
					if shipped {
						if !present {
							return &cli.UsageError{Message: "Missing required flag --" + entry.flag}
						}
						sha256[arch.Architecture(entry.architecture)] = value
					} else if present {
						return &cli.UsageError{Message: "--" + entry.flag + " is unexpected for single-arch (" + strings.Join(appImage.Architectures, ",") + ") " + appImage.ID}
					}
				}
				if err := cask.WriteCask(file, cask.State{Kind: "appimage", Version: version, Sha256: sha256}); err != nil {
					return err
				}
				fmt.Fprintf(stdout, "%s\n", file)
				return nil
			default:
				return &cli.UsageError{Message: "Unknown cask action: " + action}
			}
		},
	}
}
