package main

import (
	"io"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/commands"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	runner := cli.New(commands.Table(stdout, stderr), stdout, stderr)
	runner.SetFailurePolicy(&cli.FailurePolicy{Classify: commands.ClassifyFailure})
	return runner.Run(argv)
}
