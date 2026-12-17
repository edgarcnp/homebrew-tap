package commands

import (
	"fmt"
	"io"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/fsutil"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/release"
)

func releasePruneCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:        "release-prune",
		Summary:     "Print the stale release versions to prune (--prefix, --keep, tags...), dpkg-ordered",
		Options:     map[string]cli.Option{"prefix": stringOpt(), "keep": stringOpt()},
		Positionals: true,
		Run: func(flags *cli.Flags, positionals []string) error {
			rawKeep, err := flags.Str("keep")
			if err != nil {
				return err
			}
			keep, ok := parseNonNegativeInt(rawKeep)
			if !ok {
				return &cli.UsageError{Message: "--keep must be a non-negative integer"}
			}
			prefix, err := flags.Str("prefix")
			if err != nil {
				return err
			}
			plan, err := release.PlanReleasePrune(positionals, prefix, keep)
			if err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] retaining the newest %d; pruning %d of %d release(s)\n", keep, len(plan.Stale), len(plan.Versions))
			for _, version := range plan.Stale {
				fmt.Fprintf(stdout, "%s\n", version)
			}
			return nil
		},
	}
}

func releaseCleanupCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:        "release-cleanup",
		Summary:     "Print releases outside every current tag prefix (--prefix P [--prefix P]..., tags...)",
		Options:     map[string]cli.Option{"prefix": multiOpt()},
		Positionals: true,
		Run: func(flags *cli.Flags, positionals []string) error {
			prefixes := flags.StrList("prefix")
			stale, err := release.PlanReleaseCleanup(positionals, prefixes)
			if err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] %d release(s) outside %d current tag prefix(es)\n", len(stale), len(prefixes))
			for _, tag := range stale {
				fmt.Fprintf(stdout, "%s\n", tag)
			}
			return nil
		},
	}
}

func releaseNotesCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "release-notes",
		Summary: "Render the release-notes markdown (--app, --asset-dir, [--upstream arch=SHA=URL]..., [--output])",
		Options: map[string]cli.Option{
			"app":       stringOpt(),
			"asset-dir": stringOpt(),
			"upstream":  multiOpt(),
			"output":    stringOpt(),
			"repo":      stringOpt(),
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
			upstreams := map[arch.Architecture]release.UpstreamRecord{}
			for _, spec := range flags.StrList("upstream") {
				architecture, record, err := parseUpstreamSpec(spec)
				if err != nil {
					return err
				}
				if _, exists := upstreams[architecture]; exists {
					return &cli.UsageError{Message: "--upstream given more than once for " + string(architecture)}
				}
				upstreams[architecture] = record
			}
			assetDir, err := flags.Str("asset-dir")
			if err != nil {
				return err
			}
			notes, err := release.RenderReleaseNotes(loaded.Cask, loaded.AssetPrefix, upstreams, assetDir)
			if err != nil {
				return err
			}
			if output, present := flags.OptStr("output"); present {
				if err := fsutil.WriteFileAtomic(output, []byte(notes), 0o644); err != nil {
					return err
				}
				return nil
			}
			fmt.Fprint(stdout, notes)
			return nil
		},
	}
}
