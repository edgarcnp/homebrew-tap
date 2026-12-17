package commands

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

func pinBuilderImageCommand(stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "pin-builder-image",
		Summary: "Rewrite the pinned builder image ref in pins.json (--pins-file, --image-ref)",
		Options: map[string]cli.Option{
			"pins-file": stringOpt(),
			"image-ref": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			pinsFile, err := flags.Str("pins-file")
			if err != nil {
				return err
			}
			imageRef, err := flags.Str("image-ref")
			if err != nil {
				return err
			}
			if err := ci.PinBuilderImage(pinsFile, imageRef, os.Getenv("GITHUB_REPOSITORY_OWNER")); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] pinned image to %s\n", imageRef)
			return nil
		},
	}
}

func verifyBuilderImageCommand(stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "verify-builder-image",
		Summary: "Verify a pushed builder image against its commit, version, source and sha tag",
		Options: map[string]cli.Option{
			"pinned-ref": stringOpt(),
			"sha-ref":    stringOpt(),
			"commit":     stringOpt(),
			"source-url": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			pinnedRef, err := flags.Str("pinned-ref")
			if err != nil {
				return err
			}
			shaRef, err := flags.Str("sha-ref")
			if err != nil {
				return err
			}
			commit, err := flags.Str("commit")
			if err != nil {
				return err
			}
			sourceURL, err := flags.Str("source-url")
			if err != nil {
				return err
			}
			docker := os.Getenv("DOCKER")
			if docker == "" {
				docker = "docker"
			}
			if err := ci.VerifyBuilderImage(context.Background(), docker, pinnedRef, shaRef, commit, sourceURL); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] %s is %s's image; %s names the same digest\n", pinnedRef, commit, shaRef)
			return nil
		},
	}
}
