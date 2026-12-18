package commands

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

type buildOptions struct {
	App        *string `cli:"app"`
	Repo       string  `cli:"repo"`
	FailureOut *string `cli:"failure-out"`
}

func buildCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[buildOptions](cli.Definition[buildOptions]{
		Name:    "build",
		Summary: "Build one app's AppImage (--app, [--repo], [--failure-out F])",
		Run: func(options *buildOptions, _ cli.Context) error {
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			app, err := cli.Require("app", options.App)
			if err != nil {
				return err
			}
			runErr := build.Build(context.Background(), repo, app, stdout, stderr, build.OptionsFromEnv(os.Getenv))
			if runErr == nil {
				return nil
			}
			// CI sets TAPBUILD_FAILURE_OUT and invokes the app's build.sh shim; honor
			// the environment fragment path unless --failure-out overrides it.
			if options.FailureOut == nil {
				if envPath := os.Getenv("TAPBUILD_FAILURE_OUT"); envPath != "" {
					if verdict := ClassifyFailure(runErr); verdict != nil && verdict.Code != "" {
						if writeErr := writeFailureFragment(envPath, runErr, verdict); writeErr != nil {
							fmt.Fprintf(stderr, "ERROR: %s\n", writeErr.Error())
						}
					}
				}
			}
			return runErr
		},
	})
}
