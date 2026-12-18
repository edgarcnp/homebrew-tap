package commands

import (
	"fmt"
	"io"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

type checkOptions struct {
	All  bool   `cli:"all"`
	Repo string `cli:"repo"`
}

func checkCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[checkOptions](cli.Definition[checkOptions]{
		Name:    "check",
		Summary: "Validate every descriptor, the schema projection and every cask (--all)",
		Run: func(options *checkOptions, _ cli.Context) error {
			if !options.All {
				return &cli.UsageError{Message: "check needs --all"}
			}
			repo, err := repoFor(options.Repo)
			if err != nil {
				return err
			}
			result, err := ci.CheckAll(repo)
			if err != nil {
				return err
			}
			for _, app := range result.Checked {
				fmt.Fprintf(stdout, "checked %s\n", app)
			}
			for _, warning := range result.Warnings {
				fmt.Fprintln(stderr, warning)
			}
			if len(result.Problems) > 0 {
				for _, problem := range result.Problems {
					fmt.Fprintf(stderr, "[ERROR] %s\n", problem)
				}
				return &cli.ReportedError{Code: 1}
			}
			return nil
		},
	})
}
