package commands

import (
	"context"
	"fmt"
	"io"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

func ciCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:        "ci",
		Summary:     "Run workflow-facing logic: plan-apps | matrix | source | detect | report | publish-rollback",
		Positionals: true,
		Options: map[string]cli.Option{
			"repo":                stringOpt(),
			"failure-out":         stringOpt(),
			"app":                 stringOpt(),
			"requested":           stringOpt(),
			"tap":                 stringOpt(),
			"source-dir":          stringOpt(),
			"requested-version":   stringOpt(),
			"force-build":         boolOpt(),
			"repository":          stringOpt(),
			"source-repo":         stringOpt(),
			"source-owner":        stringOpt(),
			"requested-app":       stringOpt(),
			"detect-result":       stringOpt(),
			"build-result":        stringOpt(),
			"publish-result":      stringOpt(),
			"pin-cask-result":     stringOpt(),
			"skipped":             boolOpt(),
			"repair-cask":         boolOpt(),
			"not-ready":           boolOpt(),
			"reason":              stringOpt(),
			"resolved-version":    stringOpt(),
			"cask-version":        stringOpt(),
			"request-id":          stringOpt(),
			"run-id":              stringOpt(),
			"run-attempt":         stringOpt(),
			"fragments-dir":       stringOpt(),
			"download-outcome":    stringOpt(),
			"detect-failure-code": stringOpt(),
			"output":              stringOpt(),
			"public-output":       stringOpt(),
			"tag":                 stringOpt(),
			"release-created":     boolOpt(),
			"release-exists":      boolOpt(),
			"tag-exists":          boolOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			if len(positionals) == 0 {
				return &cli.UsageError{Message: "ci needs an action: plan-apps, matrix, source, detect, report, publish-rollback"}
			}
			if len(positionals) > 1 {
				return &cli.UsageError{Message: "unexpected argument: " + positionals[1]}
			}
			action := positionals[0]
			switch action {
			case "plan-apps":
				if err := flags.OnlyOptions("ci plan-apps", "repo", "requested", "failure-out"); err != nil {
					return err
				}
				return runPlanApps(flags, stdout, stderr)
			case "matrix":
				if err := flags.OnlyOptions("ci matrix", "repo", "app", "failure-out"); err != nil {
					return err
				}
				return runMatrix(flags, stdout)
			case "source":
				if err := flags.OnlyOptions("ci source", "source-repo", "source-owner", "failure-out"); err != nil {
					return err
				}
				return runSource(flags, stdout)
			case "detect":
				if err := flags.OnlyOptions("ci detect", "repo", "app", "tap", "source-dir", "requested-version", "force-build", "repository", "failure-out"); err != nil {
					return err
				}
				return runDetect(flags, stdout)
			case "report":
				if err := flags.OnlyOptions("ci report",
					"requested-app", "app", "detect-result", "build-result", "publish-result",
					"pin-cask-result", "skipped", "repair-cask", "not-ready", "reason",
					"resolved-version", "cask-version", "request-id", "run-id", "run-attempt",
					"fragments-dir", "download-outcome", "detect-failure-code", "output",
					"public-output", "failure-out"); err != nil {
					return err
				}
				return runReport(flags, stdout, stderr)
			case "publish-rollback":
				if err := flags.OnlyOptions("ci publish-rollback", "tag", "release-created", "release-exists", "tag-exists", "failure-out"); err != nil {
					return err
				}
				return runPublishRollback(flags, stdout, stderr)
			default:
				return &cli.UsageError{Message: "Unknown ci action: " + action}
			}
		},
	}
}

func runPlanApps(flags *cli.Flags, stdout, stderr io.Writer) error {
	repo, err := repoFor(flags)
	if err != nil {
		return err
	}
	requested, err := flags.Str("requested")
	if err != nil {
		return err
	}
	result, err := ci.PlanApps(repo, requested)
	if err != nil {
		return err
	}
	if result.Message != "" {
		fmt.Fprintln(stderr, result.Message)
	}
	for _, line := range result.OutputLines() {
		fmt.Fprintln(stdout, line)
	}
	return nil
}

func runMatrix(flags *cli.Flags, stdout io.Writer) error {
	repo, err := repoFor(flags)
	if err != nil {
		return err
	}
	app, err := flags.Str("app")
	if err != nil {
		return err
	}
	plan, err := ci.PlanBuild(repo, app)
	if err != nil {
		return err
	}
	for _, line := range plan.OutputLines() {
		fmt.Fprintln(stdout, line)
	}
	return nil
}

func runSource(flags *cli.Flags, stdout io.Writer) error {
	sourceRepo, err := flags.Str("source-repo")
	if err != nil {
		return err
	}
	sourceOwner, err := flags.Str("source-owner")
	if err != nil {
		return err
	}
	selected, err := ci.SelectSource(context.Background(), sourceRepo, sourceOwner, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "repo=%s\n", selected)
	return nil
}

func runDetect(flags *cli.Flags, stdout io.Writer) error {
	repo, err := repoFor(flags)
	if err != nil {
		return err
	}
	app, err := flags.Str("app")
	if err != nil {
		return err
	}
	tap, _ := flags.OptStr("tap")
	sourceDir, _ := flags.OptStr("source-dir")
	requested, _ := flags.OptStr("requested-version")
	repository, _ := flags.OptStr("repository")
	result, err := ci.Detect(context.Background(), ci.DetectOptions{
		Repo:             repo,
		App:              app,
		TapDir:           tap,
		SourceDir:        sourceDir,
		RequestedVersion: requested,
		ForceBuild:       flags.Bool("force-build"),
		Repository:       repository,
	}, ci.DetectDeps{})
	if err != nil {
		return err
	}
	lines, err := result.OutputLines()
	if err != nil {
		return err
	}
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	return nil
}

func runReport(flags *cli.Flags, stdout, stderr io.Writer) error {
	requestedApp, err := flags.Str("requested-app")
	if err != nil {
		return err
	}
	detectedApp, _ := flags.OptStr("app")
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
	output, err := flags.Str("output")
	if err != nil {
		return err
	}
	publicOutput, publicPresent := flags.OptStr("public-output")
	if publicPresent && publicOutput == "" {
		return &cli.UsageError{Message: "--public-output must not be empty"}
	}
	detectResult, _ := flags.OptStr("detect-result")
	buildResult, _ := flags.OptStr("build-result")
	publishResult, _ := flags.OptStr("publish-result")
	pinCaskResult, _ := flags.OptStr("pin-cask-result")
	reason, _ := flags.OptStr("reason")
	resolvedVersion, _ := flags.OptStr("resolved-version")
	caskVersion, _ := flags.OptStr("cask-version")
	requestID, _ := flags.OptStr("request-id")
	fragmentsDir, _ := flags.OptStr("fragments-dir")
	downloadOutcome, _ := flags.OptStr("download-outcome")
	detectFailureCode, _ := flags.OptStr("detect-failure-code")
	result, err := ci.WriteRunReport(ci.ReportOptions{
		DetectedApp:       detectedApp,
		RequestedApp:      requestedApp,
		RunID:             runID,
		RunAttempt:        runAttempt,
		DetectResult:      detectResult,
		BuildResult:       buildResult,
		PublishResult:     publishResult,
		PinCaskResult:     pinCaskResult,
		Skipped:           flags.Bool("skipped"),
		RepairCask:        flags.Bool("repair-cask"),
		NotReady:          flags.Bool("not-ready"),
		Reason:            reason,
		ResolvedVersion:   resolvedVersion,
		CaskVersion:       caskVersion,
		RequestID:         requestID,
		FragmentsDir:      fragmentsDir,
		DownloadOutcome:   downloadOutcome,
		DetectFailureCode: detectFailureCode,
		Output:            output,
		PublicOutput:      publicOutput,
	})
	if err != nil {
		return err
	}
	for _, file := range result.Landed {
		fmt.Fprintln(stderr, file)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintln(stderr, warning)
	}
	fmt.Fprintln(stdout, result.Written)
	return nil
}

func runPublishRollback(flags *cli.Flags, stdout, stderr io.Writer) error {
	tag, err := flags.Str("tag")
	if err != nil {
		return err
	}
	plan := ci.PlanPublishRollback(tag, flags.Bool("release-created"), flags.Bool("release-exists"), flags.Bool("tag-exists"))
	fmt.Fprintln(stderr, plan.Message)
	fmt.Fprintln(stdout, plan.Action)
	return nil
}
