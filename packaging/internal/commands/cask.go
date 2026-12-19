package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func reportCaskProblems(stderr io.Writer, d descriptor.Descriptor, file string) (int, error) {
	if _, err := os.Stat(file); err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "[ERROR] missing cask %s\n", file)
			return 1, nil
		}
		return 0, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	problems := cask.CheckCask(d, string(data))
	for _, problem := range problems {
		fmt.Fprintf(stderr, "[ERROR] %s: %s\n", caskToken(d), problem)
	}
	return len(problems), nil
}

type caskOptions struct {
	Action      *string `cli:"action"`
	App         *string `cli:"app"`
	Tap         *string `cli:"tap"`
	Version     *string `cli:"version"`
	SHA256      *string `cli:"sha256"`
	SHA256X8664 *string `cli:"sha256-x86-64"`
	SHA256Arm64 *string `cli:"sha256-arm-64"`
	Repo        string  `cli:"repo"`
}

func caskCommand(stdout, stderr io.Writer) cli.Command {
	return cli.NewCommand[caskOptions](cli.Definition[caskOptions]{
		Name:    "cask",
		Summary: "read | set-version | check a cask (--action, [--app], [--tap])",
		Run: func(options *caskOptions, ctx cli.Context) error {
			action := "read"
			if options.Action != nil {
				action = *options.Action
			}
			switch action {
			case "read":
				if err := ctx.OnlyOptions("cask read", "action", "app", "tap", "repo"); err != nil {
					return err
				}
				return caskRead(options, stdout)
			case "check":
				if err := ctx.OnlyOptions("cask check", "action", "app", "tap", "repo"); err != nil {
					return err
				}
				return caskCheck(options, stderr)
			case "set-version":
				if err := ctx.OnlyOptions("cask set-version", "action", "app", "tap", "repo", "version", "sha256", "sha256-x86-64", "sha256-arm-64"); err != nil {
					return err
				}
				return caskSetVersion(options, stdout)
			default:
				return &cli.UsageError{Message: "Unknown cask action: " + action}
			}
		},
	})
}

func caskRead(options *caskOptions, stdout io.Writer) error {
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
	state, err := cask.ReadCaskFile(caskFileFor(options.Tap, repo, loaded))
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s\n", encoded)
	return nil
}

func caskCheck(options *caskOptions, stderr io.Writer) error {
	repo, err := repoFor(options.Repo)
	if err != nil {
		return err
	}
	if options.App == nil {
		total := 0
		for _, app := range descriptor.ListApps(repo, "") {
			loaded, err := descriptor.LoadDescriptor(repo, app)
			if err != nil {
				return err
			}
			count, err := reportCaskProblems(stderr, loaded, caskFileFor(options.Tap, repo, loaded))
			if err != nil {
				return err
			}
			total += count
		}
		if total > 0 {
			return &cli.ReportedError{Code: 1}
		}
		return nil
	}
	app, err := cli.Require("app", options.App)
	if err != nil {
		return err
	}
	loaded, err := descriptor.LoadDescriptor(repo, app)
	if err != nil {
		return err
	}
	count, err := reportCaskProblems(stderr, loaded, caskFileFor(options.Tap, repo, loaded))
	if err != nil {
		return err
	}
	if count > 0 {
		return &cli.ReportedError{Code: 1}
	}
	return nil
}

func caskSetVersion(options *caskOptions, stdout io.Writer) error {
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
	file := caskFileFor(options.Tap, repo, loaded)
	version, err := cli.Require("version", options.Version)
	if err != nil {
		return err
	}
	if font, ok := loaded.(*descriptor.FontDescriptor); ok {
		for _, flag := range []struct {
			name  string
			value *string
		}{
			{"sha256-x86-64", options.SHA256X8664},
			{"sha256-arm-64", options.SHA256Arm64},
		} {
			if flag.value != nil {
				return &cli.UsageError{Message: "--" + flag.name + " is unexpected for the arch-independent " + font.ID}
			}
		}
		hash, err := cli.Require("sha256", options.SHA256)
		if err != nil {
			return err
		}
		if err := cask.WriteCask(file, cask.State{Kind: "font", Version: version, FontSHA256: hash}); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s\n", file)
		return nil
	}
	appImage, ok := loaded.(*descriptor.AppImageDescriptor)
	if !ok || appImage == nil {
		return &descriptor.DescriptorError{Message: "appimage descriptor is missing"}
	}
	if options.SHA256 != nil {
		return &cli.UsageError{Message: "--sha256 is unexpected for the per-architecture " + appImage.ID}
	}
	sha256 := map[arch.Architecture]string{}
	for _, entry := range []struct {
		architecture string
		flag         string
		value        *string
	}{
		{"amd64", "sha256-x86-64", options.SHA256X8664},
		{"arm64", "sha256-arm-64", options.SHA256Arm64},
	} {
		shipped := containsString(appImage.Architectures, entry.architecture)
		if shipped {
			if entry.value == nil || *entry.value == "" {
				return &cli.UsageError{Message: "Missing required flag --" + entry.flag}
			}
			sha256[arch.Architecture(entry.architecture)] = *entry.value
		} else if entry.value != nil {
			return &cli.UsageError{Message: "--" + entry.flag + " is unexpected for single-arch (" + strings.Join(appImage.Architectures, ",") + ") " + appImage.ID}
		}
	}
	if err := cask.WriteCask(file, cask.State{Kind: "appimage", Version: version, SHA256: sha256}); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s\n", file)
	return nil
}
