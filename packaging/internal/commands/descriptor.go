package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

type listAppsOptions struct {
	JSON bool    `cli:"json"`
	Kind *string `cli:"kind"`
	Repo string  `cli:"repo"`
}

func listAppsCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[listAppsOptions](cli.Definition[listAppsOptions]{
		Name:    "list-apps",
		Summary: "List app ids that have a descriptor ([--json], [--kind appimage|font])",
		Run: func(options *listAppsOptions, _ cli.Context) error {
			kind := ""
			if options.Kind != nil {
				value := *options.Kind
				if value != "appimage" && value != "font" {
					return &cli.UsageError{Message: "--kind must be appimage or font: " + value}
				}
				kind = value
			}
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			apps := descriptor.ListApps(repo, kind)
			if apps == nil {
				apps = []string{}
			}
			if options.JSON {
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
	})
}

type resolveAppOptions struct {
	Name *string `cli:"name"`
	Repo string  `cli:"repo"`
}

func resolveAppCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[resolveAppOptions](cli.Definition[resolveAppOptions]{
		Name:    "resolve-app",
		Summary: "Resolve an app name (id == cask token) to the app id (--name)",
		Run: func(options *resolveAppOptions, _ cli.Context) error {
			name, err := cli.Require("name", options.Name)
			if err != nil {
				return err
			}
			repo, err := repoFor(options.Repo)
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
	})
}

type descriptorOptions struct {
	App        *string `cli:"app"`
	Field      *string `cli:"field"`
	FailureOut *string `cli:"failure-out"`
	Repo       string  `cli:"repo"`
}

func descriptorCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[descriptorOptions](cli.Definition[descriptorOptions]{
		Name:    "descriptor",
		Summary: "Print a validated descriptor, or one dotted field (--app, [--field])",
		Run: func(options *descriptorOptions, _ cli.Context) error {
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
			if options.Field == nil {
				pretty, err := descriptor.MarshalPretty(loaded)
				if err != nil {
					return err
				}
				stdout.Write(pretty)
				return nil
			}
			rendered, ok, err := descriptor.LookupField(loaded, *options.Field)
			if err != nil {
				return err
			}
			if !ok {
				return &cli.UsageError{Message: "Descriptor has no field " + *options.Field}
			}
			fmt.Fprintf(stdout, "%s\n", rendered)
			return nil
		},
	})
}

func descriptorSchemaCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[struct{}](cli.Definition[struct{}]{
		Name:    "descriptor-schema",
		Summary: "Print the JSON Schema for app.json (editor validation)",
		Run: func(_ *struct{}, _ cli.Context) error {
			pretty, err := descriptor.MarshalPretty(descriptor.DescriptorJSONSchema())
			if err != nil {
				return err
			}
			stdout.Write(pretty)
			return nil
		},
	})
}

type descriptorEnvOptions struct {
	App        *string `cli:"app"`
	Format     *string `cli:"format"`
	FailureOut *string `cli:"failure-out"`
	Repo       string  `cli:"repo"`
}

func descriptorEnvCommand(stdout io.Writer) cli.Command {
	return cli.NewCommand[descriptorEnvOptions](cli.Definition[descriptorEnvOptions]{
		Name:    "descriptor-env",
		Summary: "Emit KEY=VALUE lines for $GITHUB_ENV or $GITHUB_OUTPUT (--app, [--format])",
		Run: func(options *descriptorEnvOptions, _ cli.Context) error {
			format := "env"
			if options.Format != nil {
				value := *options.Format
				if value != "env" && value != "output" {
					return &cli.UsageError{Message: "--format must be env or output"}
				}
				format = value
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
			for _, line := range descriptor.DescriptorLines(loaded, format) {
				fmt.Fprintf(stdout, "%s\n", line)
			}
			return nil
		},
	})
}
