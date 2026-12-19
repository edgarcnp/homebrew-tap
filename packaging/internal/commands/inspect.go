package commands

import (
	"fmt"
	"io"
	"strconv"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/debversion"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/gate"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
)

type metadataOptions struct {
	File  *string `cli:"file"`
	Field *string `cli:"field"`
}

func metadataCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[metadataOptions](cli.Definition[metadataOptions]{
		Name:    "metadata",
		Summary: "Read a field from a metadata document (--file, --field)",
		Run: func(options *metadataOptions, _ cli.Context) error {
			file, err := cli.Require("file", options.File)
			if err != nil {
				return err
			}
			field, err := cli.Require("field", options.Field)
			if err != nil {
				return err
			}
			value, err := metadata.ReadMetadataField(file, field)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s\n", value)
			return nil
		},
	})
}

type gateOptions struct {
	App              *string `cli:"app"`
	Tap              *string `cli:"tap"`
	RequestedVersion *string `cli:"requested-version"`
	ArtifactVersion  *string `cli:"artifact-version"`
	ReleaseExists    bool    `cli:"release-exists"`
	Force            bool    `cli:"force"`
	Repo             string  `cli:"repo"`
}

func gateCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[gateOptions](cli.Definition[gateOptions]{
		Name:    "gate",
		Summary: "Print the cask gate decision (--app, --requested-version V, [--artifact-version V], [--release-exists], [--force], [--tap])",
		Run: func(options *gateOptions, _ cli.Context) error {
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
			state, err := cask.ReadCaskFile(caskFileFor(options.Tap, repo, loaded))
			if err != nil {
				return err
			}
			requested, err := cli.Require("requested-version", options.RequestedVersion)
			if err != nil {
				return err
			}
			if _, err := guard.SingleLine(requested, "requested version"); err != nil {
				return &guard.GuardViolationError{Message: err.Error()}
			}
			var artifact *string
			if options.ArtifactVersion != nil {
				value := *options.ArtifactVersion
				if _, err := guard.SingleLine(value, "artifact version"); err != nil {
					return &guard.GuardViolationError{Message: err.Error()}
				}
				artifact = &value
			}
			decision := gate.PlanGate(gate.GateInput{
				CaskVersion:      state.Version,
				RequestedVersion: requested,
				ArtifactVersion:  artifact,
				ReleaseExists:    options.ReleaseExists,
				Force:            options.Force,
			})
			lines := []string{
				"cask_version=" + state.Version,
				"action=" + string(decision.Action),
				"reason=" + decision.Reason,
				"not_ready=" + strconv.FormatBool(decision.ReasonCode == "not-ready"),
				"skipped=" + strconv.FormatBool(decision.Action == gate.ActionSkip),
				"repair_cask=" + strconv.FormatBool(decision.Action == gate.ActionRepairCask),
			}
			for _, line := range lines {
				if _, err := guard.SingleLine(line, "gate output"); err != nil {
					return &guard.GuardViolationError{Message: err.Error()}
				}
				fmt.Fprintf(stdout, "%s\n", line)
			}
			return nil
		},
	})
}

type archOptions struct {
	Arch *string `cli:"arch"`
}

func archCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[archOptions](cli.Definition[archOptions]{
		Name:    "arch",
		Summary: "Map an arch spelling to \"<deb-arch> <appimage-arch>\" (--arch amd64|arm64|x86_64|aarch64)",
		Run: func(options *archOptions, _ cli.Context) error {
			raw, err := cli.Require("arch", options.Arch)
			if err != nil {
				return err
			}
			architecture, err := arch.ResolveArchitecture(raw)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s %s\n", architecture, arch.AppImageArch[architecture])
			return nil
		},
	})
}

type versionCompareOptions struct {
	Sort bool `cli:"sort"`
}

func versionCompareCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[versionCompareOptions](cli.Definition[versionCompareOptions]{
		Name:        "version-compare",
		Summary:     "Compare two Debian versions (-1|0|1), or sort them with --sort",
		Positionals: true,
		Run: func(options *versionCompareOptions, ctx cli.Context) error {
			positionals := ctx.Positionals
			if options.Sort {
				if len(positionals) == 0 {
					return &cli.UsageError{Message: "version-compare --sort needs at least one version"}
				}
				sorted, err := debversion.SortDebVersions(positionals)
				if err != nil {
					return err
				}
				for _, version := range sorted {
					fmt.Fprintf(stdout, "%s\n", version)
				}
				return nil
			}
			if len(positionals) != 2 {
				return &cli.UsageError{Message: "version-compare needs two version arguments"}
			}
			order, err := debversion.CompareDebVersions(positionals[0], positionals[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%d\n", int(order))
			return nil
		},
	})
}
