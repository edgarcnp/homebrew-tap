package commands

import (
	"fmt"
	"io"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

func checkCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "check",
		Summary: "Validate every descriptor, the schema projection and every cask (--all)",
		Options: map[string]cli.Option{
			"all":  boolOpt(),
			"repo": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			if !flags.Bool("all") {
				return &cli.UsageError{Message: "check needs --all"}
			}
			repo, err := repoFor(flags)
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
	}
}
