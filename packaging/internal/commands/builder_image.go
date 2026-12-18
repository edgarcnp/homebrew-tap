package commands

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/ci"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

type pinBuilderImageOptions struct {
	PinsFile *string `cli:"pins-file"`
	ImageRef *string `cli:"image-ref"`
}

func pinBuilderImageCommand(stderr io.Writer) cli.Command {
	return cli.NewCommand[pinBuilderImageOptions](cli.Definition[pinBuilderImageOptions]{
		Name:    "pin-builder-image",
		Summary: "Rewrite the pinned builder image ref in pins.json (--pins-file, --image-ref)",
		Run: func(options *pinBuilderImageOptions, _ cli.Context) error {
			pinsFile, err := cli.Require("pins-file", options.PinsFile)
			if err != nil {
				return err
			}
			imageRef, err := cli.Require("image-ref", options.ImageRef)
			if err != nil {
				return err
			}
			if err := ci.PinBuilderImage(pinsFile, imageRef, os.Getenv("GITHUB_REPOSITORY_OWNER")); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "[INFO] pinned image to %s\n", imageRef)
			return nil
		},
	})
}

type verifyBuilderImageOptions struct {
	PinnedRef *string `cli:"pinned-ref"`
	ShaRef    *string `cli:"sha-ref"`
	Commit    *string `cli:"commit"`
	SourceURL *string `cli:"source-url"`
}

func verifyBuilderImageCommand(stderr io.Writer) cli.Command {
	return cli.NewCommand[verifyBuilderImageOptions](cli.Definition[verifyBuilderImageOptions]{
		Name:    "verify-builder-image",
		Summary: "Verify a pushed builder image against its commit, version, source and sha tag",
		Run: func(options *verifyBuilderImageOptions, _ cli.Context) error {
			pinnedRef, err := cli.Require("pinned-ref", options.PinnedRef)
			if err != nil {
				return err
			}
			shaRef, err := cli.Require("sha-ref", options.ShaRef)
			if err != nil {
				return err
			}
			commit, err := cli.Require("commit", options.Commit)
			if err != nil {
				return err
			}
			sourceURL, err := cli.Require("source-url", options.SourceURL)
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
	})
}
