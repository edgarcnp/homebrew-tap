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

func reportCaskProblems(stderr io.Writer, d *descriptor.Descriptor, file string) (int, error) {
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

func caskCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "cask",
		Summary: "read | set-version | check a cask (--action, [--app], [--tap])",
		Options: map[string]cli.Option{
			"action":        stringOpt(),
			"app":           stringOpt(),
			"tap":           stringOpt(),
			"version":       stringOpt(),
			"sha256":        stringOpt(),
			"sha256-x86-64": stringOpt(),
			"sha256-arm-64": stringOpt(),
			"repo":          stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			action := "read"
			if value, present := flags.OptStr("action"); present {
				action = value
			}
			switch action {
			case "read":
				if err := flags.OnlyOptions("cask read", "action", "app", "tap", "repo"); err != nil {
					return err
				}
				return caskRead(flags, stdout)
			case "check":
				if err := flags.OnlyOptions("cask check", "action", "app", "tap", "repo"); err != nil {
					return err
				}
				return caskCheck(flags, stderr)
			case "set-version":
				if err := flags.OnlyOptions("cask set-version", "action", "app", "tap", "repo", "version", "sha256", "sha256-x86-64", "sha256-arm-64"); err != nil {
					return err
				}
				return caskSetVersion(flags, stdout)
			default:
				return &cli.UsageError{Message: "Unknown cask action: " + action}
			}
		},
	}
}

func caskRead(flags *cli.Flags, stdout io.Writer) error {
	repo, err := repoFor(flags)
	if err != nil {
		return err
	}
	app, err := flags.Str("app")
	if err != nil {
		return err
	}
	loaded, err := descriptor.LoadDescriptor(repo, app)
	if err != nil {
		return err
	}
	state, err := cask.ReadCaskFile(caskFileFor(flags, repo, loaded))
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

func caskCheck(flags *cli.Flags, stderr io.Writer) error {
	repo, err := repoFor(flags)
	if err != nil {
		return err
	}
	if _, present := flags.OptStr("app"); !present {
		total := 0
		for _, app := range descriptor.ListApps(repo, "") {
			loaded, err := descriptor.LoadDescriptor(repo, app)
			if err != nil {
				return err
			}
			count, err := reportCaskProblems(stderr, loaded, caskFileFor(flags, repo, loaded))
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
	app, err := flags.Str("app")
	if err != nil {
		return err
	}
	loaded, err := descriptor.LoadDescriptor(repo, app)
	if err != nil {
		return err
	}
	count, err := reportCaskProblems(stderr, loaded, caskFileFor(flags, repo, loaded))
	if err != nil {
		return err
	}
	if count > 0 {
		return &cli.ReportedError{Code: 1}
	}
	return nil
}

func caskSetVersion(flags *cli.Flags, stdout io.Writer) error {
	repo, err := repoFor(flags)
	if err != nil {
		return err
	}
	app, err := flags.Str("app")
	if err != nil {
		return err
	}
	loaded, err := descriptor.LoadDescriptor(repo, app)
	if err != nil {
		return err
	}
	file := caskFileFor(flags, repo, loaded)
	version, err := flags.Str("version")
	if err != nil {
		return err
	}
	if loaded.Kind == descriptor.KindFont {
		font := loaded.Font
		for _, flag := range []string{"sha256-x86-64", "sha256-arm-64"} {
			if _, present := flags.OptStr(flag); present {
				return &cli.UsageError{Message: "--" + flag + " is unexpected for the arch-independent " + font.ID}
			}
		}
		hash, err := flags.Str("sha256")
		if err != nil {
			return err
		}
		if err := cask.WriteCask(file, cask.State{Kind: "font", Version: version, FontSha256: hash}); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s\n", file)
		return nil
	}
	appImage := loaded.AppImage
	if _, present := flags.OptStr("sha256"); present {
		return &cli.UsageError{Message: "--sha256 is unexpected for the per-architecture " + appImage.ID}
	}
	sha256 := map[arch.Architecture]string{}
	for _, entry := range []struct {
		architecture string
		flag         string
	}{{"amd64", "sha256-x86-64"}, {"arm64", "sha256-arm-64"}} {
		value, present := flags.OptStr(entry.flag)
		shipped := containsString(appImage.Architectures, entry.architecture)
		if shipped {
			if !present {
				return &cli.UsageError{Message: "Missing required flag --" + entry.flag}
			}
			sha256[arch.Architecture(entry.architecture)] = value
		} else if present {
			return &cli.UsageError{Message: "--" + entry.flag + " is unexpected for single-arch (" + strings.Join(appImage.Architectures, ",") + ") " + appImage.ID}
		}
	}
	if err := cask.WriteCask(file, cask.State{Kind: "appimage", Version: version, Sha256: sha256}); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s\n", file)
	return nil
}
