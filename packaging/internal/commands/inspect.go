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
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
)

func metadataCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "metadata",
		Summary: "Read a field from a metadata document (--file, --field)",
		Options: map[string]cli.Option{
			"file":  stringOpt(),
			"field": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			file, err := flags.Str("file")
			if err != nil {
				return err
			}
			field, err := flags.Str("field")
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
	}
}

func gateCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "gate",
		Summary: "Print the cask gate decision (--app, --requested-version V, [--artifact-version V], [--release-exists], [--force], [--tap])",
		Options: map[string]cli.Option{
			"app":               stringOpt(),
			"tap":               stringOpt(),
			"requested-version": stringOpt(),
			"artifact-version":  stringOpt(),
			"release-exists":    boolOpt(),
			"force":             boolOpt(),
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
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			state, err := cask.ReadCaskFile(caskFileFor(flags, repo, &descriptor.Descriptor{Kind: descriptor.KindAppImage, AppImage: loaded}))
			if err != nil {
				return err
			}
			requested, err := flags.Str("requested-version")
			if err != nil {
				return err
			}
			var artifact *string
			if value, present := flags.OptStr("artifact-version"); present {
				artifact = &value
			}
			decision := gate.PlanGate(gate.GateInput{
				CaskVersion:      state.Version,
				RequestedVersion: requested,
				ArtifactVersion:  artifact,
				ReleaseExists:    flags.Bool("release-exists"),
				Force:            flags.Bool("force"),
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
				fmt.Fprintf(stdout, "%s\n", line)
			}
			return nil
		},
	}
}

func archCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "arch",
		Summary: "Map an arch spelling to \"<deb-arch> <appimage-arch>\" (--arch amd64|arm64|x86_64|aarch64)",
		Options: map[string]cli.Option{
			"arch": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			raw, err := flags.Str("arch")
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
	}
}

func versionCompareCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:        "version-compare",
		Summary:     "Compare two Debian versions (-1|0|1), or sort them with --sort",
		Options:     map[string]cli.Option{"sort": boolOpt()},
		Positionals: true,
		Run: func(flags *cli.Flags, positionals []string) error {
			if flags.Bool("sort") {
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
			if len(positionals) < 2 {
				return &cli.UsageError{Message: "version-compare needs two version arguments"}
			}
			order, err := debversion.CompareDebVersions(positionals[0], positionals[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%d\n", int(order))
			return nil
		},
	}
}
