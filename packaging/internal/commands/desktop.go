package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/desktop"
)

type checkDesktopEntriesOptions struct {
	App             *string `cli:"app"`
	ApplicationsDir *string `cli:"applications-dir"`
	Repo            string  `cli:"repo"`
}

func checkDesktopEntriesCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[checkDesktopEntriesOptions](cli.Definition[checkDesktopEntriesOptions]{
		Name:    "check-desktop-entries",
		Summary: "Check that an installed app left exactly one desktop entry (--app, [--applications-dir])",
		Run: func(options *checkDesktopEntriesOptions, _ cli.Context) error {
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
			applicationsDir := defaultApplicationsDir()
			if options.ApplicationsDir != nil {
				applicationsDir = *options.ApplicationsDir
			}
			result, err := desktop.Check(loaded, applicationsDir)
			if err != nil {
				var missing *desktop.MissingApplicationsDirError
				if errors.As(err, &missing) {
					fmt.Fprintf(stderr, "%s: %s\n", app, missing.Error())
					return &cli.ReportedError{Code: 1}
				}
				return err
			}
			count := len(result.Found)
			if count == 1 && result.Found[0] == result.Expected {
				fmt.Fprintf(stdout, "ok %s: %s\n", app, result.Expected)
				return nil
			}
			if count == 0 {
				fmt.Fprintf(stderr, "%s: no desktop entry in %s\n", app, applicationsDir)
				return &cli.ReportedError{Code: 1}
			}
			if count == 1 {
				fmt.Fprintf(stderr, "%s: expected %s, found %s\n", app, result.Expected, result.Found[0])
				return &cli.ReportedError{Code: 1}
			}
			fmt.Fprintf(stderr, "%s: %d desktop entries for one app: %s\n", app, count, strings.Join(result.Found, " "))
			return &cli.ReportedError{Code: 1}
		},
	})
}

func defaultApplicationsDir() string {
	base := os.Getenv("HOMEBREW_XDG_DATA_HOME")
	if base == "" {
		base = os.Getenv("XDG_DATA_HOME")
	}
	if base == "" {
		base = os.Getenv("HOME") + "/.local/share"
	}
	return filepath.Join(base, "applications")
}
