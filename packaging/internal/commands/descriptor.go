package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func listAppsCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "list-apps",
		Summary: "List app ids that have a descriptor ([--json], [--kind appimage|font])",
		Options: map[string]cli.Option{
			"json": boolOpt(),
			"kind": stringOpt(),
			"repo": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			kind := ""
			if value, present := flags.OptStr("kind"); present {
				if value != "appimage" && value != "font" {
					return &cli.UsageError{Message: "--kind must be appimage or font: " + value}
				}
				kind = value
			}
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			apps := descriptor.ListApps(repo, kind)
			if apps == nil {
				apps = []string{}
			}
			if flags.Bool("json") {
				encoded, err := json.Marshal(apps)
				if err != nil {
					return err
				}
				fmt.Fprintf(stdout, "%s\n", encoded)
				return nil
			}
			for _, app := range apps {
				fmt.Fprintf(stdout, "%s\n", app)
			}
			return nil
		},
	}
}

func resolveAppCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "resolve-app",
		Summary: "Resolve an app name (id == cask token) to the app id (--name)",
		Options: map[string]cli.Option{
			"name": stringOpt(),
			"repo": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			name, err := flags.Str("name")
			if err != nil {
				return err
			}
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app := descriptor.ResolveApp(repo, name)
			if app == nil {
				fmt.Fprintf(stderr, "[ERROR] unknown app '%s' (known: %s)\n", name, strings.Join(descriptor.ListApps(repo, ""), ", "))
				return &cli.ReportedError{Code: 1}
			}
			fmt.Fprintf(stdout, "%s\n", *app)
			return nil
		},
	}
}

func descriptorCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "descriptor",
		Summary: "Print a validated descriptor, or one dotted field (--app, [--field])",
		Options: map[string]cli.Option{
			"app":         stringOpt(),
			"field":       stringOpt(),
			"failure-out": stringOpt(),
			"repo":        stringOpt(),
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
			field, hasField := flags.OptStr("field")
			if !hasField {
				pretty, err := descriptor.MarshalPretty(loaded)
				if err != nil {
					return err
				}
				stdout.Write(pretty)
				return nil
			}
			rendered, ok, err := descriptor.LookupField(loaded, field)
			if err != nil {
				return err
			}
			if !ok {
				return &cli.UsageError{Message: "Descriptor has no field " + field}
			}
			fmt.Fprintf(stdout, "%s\n", rendered)
			return nil
		},
	}
}

func descriptorSchemaCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "descriptor-schema",
		Summary: "Print the JSON Schema for app.json (editor validation)",
		Options: map[string]cli.Option{},
		Run: func(flags *cli.Flags, positionals []string) error {
			pretty, err := descriptor.MarshalPretty(descriptor.DescriptorJSONSchema())
			if err != nil {
				return err
			}
			stdout.Write(pretty)
			return nil
		},
	}
}

func descriptorEnvCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "descriptor-env",
		Summary: "Emit KEY=VALUE lines for $GITHUB_ENV or $GITHUB_OUTPUT (--app, [--format])",
		Options: map[string]cli.Option{
			"app":         stringOpt(),
			"format":      stringOpt(),
			"failure-out": stringOpt(),
			"repo":        stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			format := "env"
			if value, present := flags.OptStr("format"); present {
				if value != "env" && value != "output" {
					return &cli.UsageError{Message: "--format must be env or output"}
				}
				format = value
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
			for _, line := range descriptor.DescriptorLines(loaded, format) {
				fmt.Fprintf(stdout, "%s\n", line)
			}
			return nil
		},
	}
}
