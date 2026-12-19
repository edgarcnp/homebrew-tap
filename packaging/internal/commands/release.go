package commands

import (
	"fmt"
	"io"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/release"
)

type releasePruneOptions struct {
	Prefix *string `cli:"prefix"`
	Keep   *string `cli:"keep"`
}

func releasePruneCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[releasePruneOptions](cli.Definition[releasePruneOptions]{
		Name:        "release-prune",
		Summary:     "Print the stale release versions to prune (--prefix, --keep, tags...), dpkg-ordered",
		Positionals: true,
		Run: func(options *releasePruneOptions, ctx cli.Context) error {
			rawKeep, err := cli.Require("keep", options.Keep)
			if err != nil {
				return err
			}
			keep, ok := parseNonNegativeInt(rawKeep)
			if !ok {
				return &cli.UsageError{Message: "--keep must be a non-negative integer"}
			}
			prefix, err := cli.Require("prefix", options.Prefix)
			if err != nil {
				return err
			}
			plan, err := release.PlanReleasePrune(ctx.Positionals, prefix, keep)
			if err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] retaining the newest %d; pruning %d of %d release(s)\n", keep, len(plan.Stale), len(plan.Versions))
			for _, version := range plan.Stale {
				fmt.Fprintf(stdout, "%s\n", version)
			}
			return nil
		},
	})
}

type releaseCleanupOptions struct {
	Prefix []string `cli:"prefix"`
}

func releaseCleanupCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[releaseCleanupOptions](cli.Definition[releaseCleanupOptions]{
		Name:        "release-cleanup",
		Summary:     "Print releases outside every current tag prefix (--prefix P [--prefix P]..., tags...)",
		Positionals: true,
		Run: func(options *releaseCleanupOptions, ctx cli.Context) error {
			prefixes := options.Prefix
			stale, err := release.PlanReleaseCleanup(ctx.Positionals, prefixes)
			if err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] %d release(s) outside %d current tag prefix(es)\n", len(stale), len(prefixes))
			for _, tag := range stale {
				fmt.Fprintf(stdout, "%s\n", tag)
			}
			return nil
		},
	})
}

type releaseNotesOptions struct {
	App      *string  `cli:"app"`
	AssetDir *string  `cli:"asset-dir"`
	Upstream []string `cli:"upstream"`
	Output   *string  `cli:"output"`
	Repo     string   `cli:"repo"`
}

func releaseNotesCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[releaseNotesOptions](cli.Definition[releaseNotesOptions]{
		Name:    "release-notes",
		Summary: "Render the release-notes markdown (--app, --asset-dir, [--upstream arch=SHA=URL]..., [--output])",
		Run: func(options *releaseNotesOptions, _ cli.Context) error {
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
			upstreams := map[arch.Architecture]release.UpstreamRecord{}
			for _, spec := range options.Upstream {
				architecture, record, err := parseUpstreamSpec(spec)
				if err != nil {
					return err
				}
				if _, exists := upstreams[architecture]; exists {
					return &cli.UsageError{Message: "--upstream given more than once for " + string(architecture)}
				}
				upstreams[architecture] = record
			}
			assetDir, err := cli.Require("asset-dir", options.AssetDir)
			if err != nil {
				return err
			}
			notes, err := release.RenderReleaseNotes(loaded.Cask, loaded.AssetPrefix, upstreams, assetDir)
			if err != nil {
				return err
			}
			if options.Output != nil {
				if *options.Output == "" {
					return &cli.UsageError{Message: "--output must not be empty"}
				}
				if err := atomicfile.Write(*options.Output, []byte(notes), 0o644); err != nil {
					return err
				}
				return nil
			}
			fmt.Fprint(stdout, notes)
			return nil
		},
	})
}
