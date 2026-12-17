package main

import (
	"io"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

// commands is the CLI composition root; Phase 1 registers the real command
// table here.
var commands = []cli.Command{}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	return cli.New(commands, stdout, stderr).Run(argv)
}
