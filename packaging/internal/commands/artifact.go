package commands

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

type resolveOptions struct {
	App              *string `cli:"app"`
	Arch             *string `cli:"arch"`
	RequestedVersion *string `cli:"requested-version"`
	OutputDir        *string `cli:"output-dir"`
	Metadata         *string `cli:"metadata"`
	MetadataOnly     bool    `cli:"metadata-only"`
	FailureOut       *string `cli:"failure-out"`
	Repo             string  `cli:"repo"`
}

func resolveCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[resolveOptions](cli.Definition[resolveOptions]{
		Name:    "resolve",
		Summary: "Resolve the requested version's metadata (--app, --arch <amd64|arm64>, --requested-version, --output-dir, --metadata, [--metadata-only], [--failure-out F])",
		Run: func(options *resolveOptions, _ cli.Context) error {
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			app, err := cli.Require("app", options.App)
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadDescriptor(repo, app)
			if err != nil {
				return err
			}
			font, isFont := loaded.(*descriptor.FontDescriptor)
			if isFont {
				if options.Arch != nil {
					return &cli.UsageError{Message: "--arch is unexpected for the arch-independent " + loaded.DescriptorID()}
				}
			} else if options.Arch == nil {
				return &cli.UsageError{Message: "Missing required flag --arch"}
			}
			architecture := "amd64"
			if options.Arch != nil {
				architecture = *options.Arch
			}
			if architecture != "amd64" && architecture != "arm64" {
				return &cli.UsageError{Message: "--arch must be one of amd64, arm64"}
			}
			requestedVersion, err := cli.Require("requested-version", options.RequestedVersion)
			if err != nil {
				return err
			}
			outputDir, err := cli.Require("output-dir", options.OutputDir)
			if err != nil {
				return err
			}
			metadataPath, err := cli.Require("metadata", options.Metadata)
			if err != nil {
				return err
			}
			token := os.Getenv("GITHUB_TOKEN")
			if token == "" {
				token = os.Getenv("GH_TOKEN")
			}
			request := artifact.ResolveRequest{
				Architecture:     arch.Architecture(architecture),
				RequestedVersion: requestedVersion,
				AllowPrerelease:  isFont && font != nil && font.Channel == "prerelease",
				OutputDir:        outputDir,
				MetadataPath:     metadataPath,
				MetadataOnly:     options.MetadataOnly,
				Token:            token,
				RepoRoot:         repo.Root,
			}
			art, err := loaded.DescriptorArtifact()
			if err != nil {
				return err
			}
			outcome, err := artifact.ResolveWith(artifact.NewClient(), art, request)
			if err != nil {
				return err
			}
			if outcome.Status == artifact.StatusNotReady {
				return &artifact.NotReadyError{Message: outcome.Detail}
			}
			printed := metadataPath
			if outcome.Metadata.Path != nil {
				printed = *outcome.Metadata.Path
			}
			fmt.Fprintf(stdout, "%s\n", printed)
			return nil
		},
	})
}

type neutralizeOptions struct {
	App        *string `cli:"app"`
	AppDir     *string `cli:"appdir"`
	FailureOut *string `cli:"failure-out"`
	Repo       string  `cli:"repo"`
}

func neutralizeCommand(stderr io.Writer) cli.Command {
	return cli.NewCommand[neutralizeOptions](cli.Definition[neutralizeOptions]{
		Name:    "neutralize",
		Summary: "Neutralize the in-AppDir updater (--app, --appdir, [--failure-out F])",
		Run: func(options *neutralizeOptions, _ cli.Context) error {
			appdir, err := cli.Require("appdir", options.AppDir)
			if err != nil {
				return err
			}
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			app, err := cli.Require("app", options.App)
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			report, err := build.NeutralizeUpdater(loaded, appdir)
			if err != nil {
				return err
			}
			for _, file := range report.PatchedFiles {
				fmt.Fprintf(stderr, "[INFO] patched %s\n", file)
			}
			for _, file := range report.RemovedFeedFiles {
				fmt.Fprintf(stderr, "[INFO] removed update feed %s\n", file)
			}
			if len(report.RemovedJSONKeys) > 0 {
				fmt.Fprintf(stderr, "[INFO] removed %s\n", strings.Join(report.RemovedJSONKeys, ", "))
			}
			for _, warning := range report.Warnings {
				fmt.Fprintf(stderr, "[WARN] %s\n", warning)
			}
			if loaded.Updater.ResidualScan != nil && len(report.Survivors) == 0 {
				fmt.Fprintf(stderr, "[INFO] verified no residual updater endpoints in %s\n", appdir)
			}
			return nil
		},
	})
}

type finalizeOptions struct {
	App    *string `cli:"app"`
	AppDir *string `cli:"appdir"`
	Repo   string  `cli:"repo"`
}

func finalizeCommand(stderr io.Writer) cli.Command {
	return cli.NewCommand[finalizeOptions](cli.Definition[finalizeOptions]{
		Name:    "finalize",
		Summary: "Write AppDir .env and install the runtime hook (--app, --appdir)",
		Run: func(options *finalizeOptions, _ cli.Context) error {
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			app, err := cli.Require("app", options.App)
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			appdir, err := cli.Require("appdir", options.AppDir)
			if err != nil {
				return err
			}
			notes, err := build.FinalizeAppEmbedded(loaded, appdir, repo.AppsDir())
			if err != nil {
				return err
			}
			for _, note := range notes {
				fmt.Fprintf(stderr, "[INFO] %s\n", note)
			}
			return nil
		},
	})
}

type renderDesktopOptions struct {
	App     *string `cli:"app"`
	AppDir  *string `cli:"appdir"`
	Version *string `cli:"version"`
	Repo    string  `cli:"repo"`
}

func renderDesktopCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[renderDesktopOptions](cli.Definition[renderDesktopOptions]{
		Name:    "render-desktop",
		Summary: "Render the desktop entry into the AppDir (--app, --version, --appdir)",
		Run: func(options *renderDesktopOptions, _ cli.Context) error {
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			app, err := cli.Require("app", options.App)
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			appdir, err := cli.Require("appdir", options.AppDir)
			if err != nil {
				return err
			}
			version, err := cli.Require("version", options.Version)
			if err != nil {
				return err
			}
			destination := filepath.Join(appdir, build.LauncherID(loaded)+".desktop")
			if err := build.WriteDesktopEntry(loaded, version, repo.AppsDir(), destination); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s\n", destination)
			return nil
		},
	})
}
