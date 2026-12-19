package commands

import (
	"context"
	"fmt"
	"io"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

type ciOptions struct {
	Repo              string  `cli:"repo"`
	FailureOut        *string `cli:"failure-out"`
	App               *string `cli:"app"`
	Requested         *string `cli:"requested"`
	Tap               string  `cli:"tap"`
	SourceDir         string  `cli:"source-dir"`
	RequestedVersion  string  `cli:"requested-version"`
	ForceBuild        bool    `cli:"force-build"`
	Repository        string  `cli:"repository"`
	SourceRepo        *string `cli:"source-repo"`
	SourceOwner       *string `cli:"source-owner"`
	RequestedApp      *string `cli:"requested-app"`
	DetectResult      string  `cli:"detect-result"`
	BuildResult       string  `cli:"build-result"`
	PublishResult     string  `cli:"publish-result"`
	PinCaskResult     string  `cli:"pin-cask-result"`
	Skipped           bool    `cli:"skipped"`
	RepairCask        bool    `cli:"repair-cask"`
	NotReady          bool    `cli:"not-ready"`
	Reason            string  `cli:"reason"`
	ResolvedVersion   string  `cli:"resolved-version"`
	CaskVersion       string  `cli:"cask-version"`
	RequestID         string  `cli:"request-id"`
	RunID             *string `cli:"run-id"`
	RunAttempt        *string `cli:"run-attempt"`
	FragmentsDir      string  `cli:"fragments-dir"`
	DownloadOutcome   string  `cli:"download-outcome"`
	DetectFailureCode string  `cli:"detect-failure-code"`
	Output            *string `cli:"output"`
	PublicOutput      *string `cli:"public-output"`
	Tag               *string `cli:"tag"`
	ReleaseCreated    bool    `cli:"release-created"`
	ReleaseExists     bool    `cli:"release-exists"`
	TagExists         bool    `cli:"tag-exists"`
}

func ciCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[ciOptions](cli.Definition[ciOptions]{
		Name:        "ci",
		Summary:     "Run workflow-facing logic: plan-apps | matrix | source | detect | report | publish-rollback",
		Positionals: true,
		Run: func(options *ciOptions, ctx cli.Context) error {
			positionals := ctx.Positionals
			if len(positionals) == 0 {
				return &cli.UsageError{Message: "ci needs an action: plan-apps, matrix, source, detect, report, publish-rollback"}
			}
			if len(positionals) > 1 {
				return &cli.UsageError{Message: "unexpected argument: " + positionals[1]}
			}
			action := positionals[0]
			switch action {
			case "plan-apps":
				if err := ctx.OnlyOptions("ci plan-apps", "repo", "requested", "failure-out"); err != nil {
					return err
				}
				return runPlanApps(options, stdout, stderr)
			case "matrix":
				if err := ctx.OnlyOptions("ci matrix", "repo", "app", "failure-out"); err != nil {
					return err
				}
				return runMatrix(options, stdout)
			case "source":
				if err := ctx.OnlyOptions("ci source", "source-repo", "source-owner", "failure-out"); err != nil {
					return err
				}
				return runSource(options, stdout)
			case "detect":
				if err := ctx.OnlyOptions("ci detect", "repo", "app", "tap", "source-dir", "requested-version", "force-build", "repository", "failure-out"); err != nil {
					return err
				}
				return runDetect(options, stdout)
			case "report":
				if err := ctx.OnlyOptions("ci report",
					"requested-app", "app", "detect-result", "build-result", "publish-result",
					"pin-cask-result", "skipped", "repair-cask", "not-ready", "reason",
					"resolved-version", "cask-version", "request-id", "run-id", "run-attempt",
					"fragments-dir", "download-outcome", "detect-failure-code", "output",
					"public-output", "failure-out"); err != nil {
					return err
				}
				return runReport(options, stdout, stderr)
			case "publish-rollback":
				if err := ctx.OnlyOptions("ci publish-rollback", "tag", "release-created", "release-exists", "tag-exists", "failure-out"); err != nil {
					return err
				}
				return runPublishRollback(options, stdout, stderr)
			default:
				return &cli.UsageError{Message: "Unknown ci action: " + action}
			}
		},
	})
}

func runPlanApps(options *ciOptions, stdout, stderr io.Writer) error {
	repo, err := repoFor(options.Repo)
	if err != nil {
		return err
	}
	requested, err := cli.Require("requested", options.Requested)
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

func runMatrix(options *ciOptions, stdout io.Writer) error {
	repo, err := repoFor(options.Repo)
	if err != nil {
		return err
	}
	app, err := cli.Require("app", options.App)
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

func runSource(options *ciOptions, stdout io.Writer) error {
	sourceRepo, err := cli.Require("source-repo", options.SourceRepo)
	if err != nil {
		return err
	}
	sourceOwner, err := cli.Require("source-owner", options.SourceOwner)
	if err != nil {
		return err
	}
	selected, err := ci.SelectSource(context.Background(), sourceRepo, sourceOwner, nil)
	if err != nil {
		return err
	}
	if _, err := guard.SingleLine(selected, "selected source repository"); err != nil {
		return &guard.GuardViolationError{Message: err.Error()}
	}
	fmt.Fprintf(stdout, "repo=%s\n", selected)
	return nil
}

func runDetect(options *ciOptions, stdout io.Writer) error {
	repo, err := repoFor(options.Repo)
	if err != nil {
		return err
	}
	app, err := cli.Require("app", options.App)
	if err != nil {
		return err
	}
	result, err := ci.Detect(context.Background(), ci.DetectOptions{
		Repo:             repo,
		App:              app,
		TapDir:           options.Tap,
		SourceDir:        options.SourceDir,
		RequestedVersion: options.RequestedVersion,
		ForceBuild:       options.ForceBuild,
		Repository:       options.Repository,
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

func runReport(options *ciOptions, stdout, stderr io.Writer) error {
	requestedApp, err := cli.Require("requested-app", options.RequestedApp)
	if err != nil {
		return err
	}
	detectedApp := ""
	if options.App != nil {
		detectedApp = *options.App
	}
	rawRunID, err := cli.Require("run-id", options.RunID)
	if err != nil {
		return err
	}
	runID, ok := parsePositiveInt64(rawRunID)
	if !ok {
		return &cli.UsageError{Message: "--run-id must be a positive run number, got \"" + rawRunID + "\""}
	}
	rawRunAttempt, err := cli.Require("run-attempt", options.RunAttempt)
	if err != nil {
		return err
	}
	runAttempt, ok := parsePositiveInt64(rawRunAttempt)
	if !ok {
		return &cli.UsageError{Message: "--run-attempt must be a positive attempt number, got \"" + rawRunAttempt + "\""}
	}
	output, err := cli.Require("output", options.Output)
	if err != nil {
		return err
	}
	publicOutput := ""
	publicPresent := options.PublicOutput != nil
	if publicPresent {
		publicOutput = *options.PublicOutput
		if publicOutput == "" {
			return &cli.UsageError{Message: "--public-output must not be empty"}
		}
		if err := requireDistinctOutputPaths(output, publicOutput); err != nil {
			return err
		}
	}
	result, err := ci.WriteRunReport(ci.ReportOptions{
		DetectedApp:       detectedApp,
		RequestedApp:      requestedApp,
		RunID:             runID,
		RunAttempt:        runAttempt,
		DetectResult:      options.DetectResult,
		BuildResult:       options.BuildResult,
		PublishResult:     options.PublishResult,
		PinCaskResult:     options.PinCaskResult,
		Skipped:           options.Skipped,
		RepairCask:        options.RepairCask,
		NotReady:          options.NotReady,
		Reason:            options.Reason,
		ResolvedVersion:   options.ResolvedVersion,
		CaskVersion:       options.CaskVersion,
		RequestID:         options.RequestID,
		FragmentsDir:      options.FragmentsDir,
		DownloadOutcome:   options.DownloadOutcome,
		DetectFailureCode: options.DetectFailureCode,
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

func runPublishRollback(options *ciOptions, stdout, stderr io.Writer) error {
	tag, err := cli.Require("tag", options.Tag)
	if err != nil {
		return err
	}
	plan := ci.PlanPublishRollback(tag, options.ReleaseCreated, options.ReleaseExists, options.TagExists)
	fmt.Fprintln(stderr, plan.Message)
	fmt.Fprintln(stdout, plan.Action)
	return nil
}
