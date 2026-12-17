package commands

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func resolveCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "resolve",
		Summary: "Resolve the requested version's metadata (--app, --arch <amd64|arm64>, --requested-version, --output-dir, --metadata, [--metadata-only], [--failure-out F])",
		Options: map[string]cli.Option{
			"app":               stringOpt(),
			"arch":              stringOpt(),
			"requested-version": stringOpt(),
			"output-dir":        stringOpt(),
			"metadata":          stringOpt(),
			"metadata-only":     boolOpt(),
			"failure-out":       stringOpt(),
			"repo":              stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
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
			archFlag, archPresent := flags.OptStr("arch")
			if loaded.Kind == descriptor.KindFont {
				if archPresent {
					return &cli.UsageError{Message: "--arch is unexpected for the arch-independent " + loaded.ID()}
				}
			} else if !archPresent {
				return &cli.UsageError{Message: "Missing required flag --arch"}
			}
			architecture := "amd64"
			if archPresent {
				architecture = archFlag
			}
			if architecture != "amd64" && architecture != "arm64" {
				return &cli.UsageError{Message: "--arch must be one of amd64, arm64"}
			}
			requestedVersion, err := flags.Str("requested-version")
			if err != nil {
				return err
			}
			outputDir, err := flags.Str("output-dir")
			if err != nil {
				return err
			}
			metadataPath, err := flags.Str("metadata")
			if err != nil {
				return err
			}
			token := os.Getenv("GITHUB_TOKEN")
			if token == "" {
				token = os.Getenv("GH_TOKEN")
			}
			request := artifact.ResolveRequest{
				Architecture:     core.Architecture(architecture),
				RequestedVersion: requestedVersion,
				AllowPrerelease:  loaded.Kind == descriptor.KindFont && loaded.Font != nil && loaded.Font.Channel == "prerelease",
				OutputDir:        outputDir,
				MetadataPath:     metadataPath,
				MetadataOnly:     flags.Bool("metadata-only"),
				Token:            token,
				RepoRoot:         repo.Root,
			}
			var art descriptor.Artifact
			if loaded.Kind == descriptor.KindFont {
				if loaded.Font == nil {
					return &core.DescriptorError{Message: "font descriptor is missing"}
				}
				fontArtifact := loaded.Font.Artifact
				art = descriptor.Artifact{Kind: "github-release", GitHubRelease: &fontArtifact}
			} else {
				if loaded.AppImage == nil {
					return &core.DescriptorError{Message: "appimage descriptor is missing"}
				}
				art = loaded.AppImage.Artifact
			}
			outcome, err := artifact.ResolveWith(artifact.NewClient(), art, request)
			if err != nil {
				return err
			}
			if outcome.Status == artifact.StatusNotReady {
				return &core.NotReadyError{Message: outcome.Detail}
			}
			printed := metadataPath
			if outcome.Metadata.Path != nil {
				printed = *outcome.Metadata.Path
			}
			fmt.Fprintf(stdout, "%s\n", printed)
			return nil
		},
	}
}

func neutralizeCommand(stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "neutralize",
		Summary: "Neutralize the in-AppDir updater (--app, --appdir, [--failure-out F])",
		Options: map[string]cli.Option{
			"app":         stringOpt(),
			"appdir":      stringOpt(),
			"failure-out": stringOpt(),
			"repo":        stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			appdir, err := flags.Str("appdir")
			if err != nil {
				return err
			}
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app, err := flags.Str("app")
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
	}
}

func finalizeCommand(stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "finalize",
		Summary: "Write AppDir .env and install the runtime hook (--app, --appdir)",
		Options: map[string]cli.Option{
			"app":    stringOpt(),
			"appdir": stringOpt(),
			"repo":   stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app, err := flags.Str("app")
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			appdir, err := flags.Str("appdir")
			if err != nil {
				return err
			}
			notes, err := build.FinalizeApp(loaded, appdir, repo.AppsDir(), filepath.Join(repo.PackagingDir(), "lib", "shell", "wayland-only.hook"))
			if err != nil {
				return err
			}
			for _, note := range notes {
				fmt.Fprintf(stderr, "[INFO] %s\n", note)
			}
			return nil
		},
	}
}

func renderDesktopCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "render-desktop",
		Summary: "Render the desktop entry into the AppDir (--app, --version, --appdir)",
		Options: map[string]cli.Option{
			"app":     stringOpt(),
			"appdir":  stringOpt(),
			"version": stringOpt(),
			"repo":    stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app, err := flags.Str("app")
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			appdir, err := flags.Str("appdir")
			if err != nil {
				return err
			}
			version, err := flags.Str("version")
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
	}
}
