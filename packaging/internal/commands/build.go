package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

func buildCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "build",
		Summary: "Build one app's AppImage (--app, [--repo], [--failure-out F])",
		Options: map[string]cli.Option{
			"app":         stringOpt(),
			"repo":        stringOpt(),
			"failure-out": stringOpt(),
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
			runErr := build.Build(context.Background(), repo, app, stdout, stderr)
			if runErr == nil {
				return nil
			}
			// CI sets FBR_FAILURE_OUT and invokes the app's build.sh shim; honor
			// the environment fragment path unless --failure-out overrides it.
			if _, explicit := flags.OptStr("failure-out"); !explicit {
				if envPath := os.Getenv("FBR_FAILURE_OUT"); envPath != "" {
					if verdict := ClassifyFailure(runErr); verdict != nil {
						message := runErr.Error()
						var messenger interface{ FailureMessage() string }
						if errors.As(runErr, &messenger) {
							message = messenger.FailureMessage()
						}
						if _, writeErr := report.WriteFailureFragment(envPath, report.FailureFragment{
							Code:     verdict.Code,
							Message:  message,
							Evidence: verdict.Evidence,
						}); writeErr != nil {
							fmt.Fprintf(stderr, "ERROR: %s\n", writeErr.Error())
						}
					}
				}
			}
			return runErr
		},
	}
}
