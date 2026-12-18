package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
)

func runCLI(commands []cli.Command, argv []string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.New(commands, &stdout, &stderr).Run(argv)
	return code, stdout.String(), stderr.String()
}

func placeholderCommand(name, summary string) cli.Command {
	return cli.NewCommand[struct{}](cli.Definition[struct{}]{
		Name:    name,
		Summary: summary,
	})
}

func demoCommands() []cli.Command {
	return []cli.Command{
		placeholderCommand("demo", "Show demo"),
		placeholderCommand("list-apps", "List app ids"),
	}
}

type dispatchOptions struct {
	App    *string  `cli:"app"`
	JSON   bool     `cli:"json"`
	Tag    []string `cli:"tag"`
	Unused *string  `cli:"unused"`
}

type requiredAppOptions struct {
	App *string `cli:"app"`
}

type badOptions struct {
	App  *string `cli:"app"`
	JSON bool    `cli:"json"`
}

type onlyOptions struct {
	Action *string `cli:"action"`
	App    *string `cli:"app"`
	JSON   bool    `cli:"json"`
	Zeta   *string `cli:"zeta"`
	Alpha  *string `cli:"alpha"`
}

func TestUsageFormatsCommandTable(t *testing.T) {
	got := cli.Usage([]cli.Command{
		placeholderCommand("list-apps", "List app ids"),
		placeholderCommand("version-compare", "Compare versions"),
	})
	want := "tapbuild <command> [flags]\n\nCommands:\n" +
		"  list-apps          List app ids\n" +
		"  version-compare    Compare versions\n"
	if got != want {
		t.Fatalf("usage mismatch\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestRunNoArgsPrintsUsageAndExits2(t *testing.T) {
	commands := demoCommands()
	code, stdout, stderr := runCLI(commands, nil)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stdout != cli.Usage(commands) {
		t.Fatalf("stdout = %q, want usage", stdout)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
}

func TestRunHelpExits0(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		commands := demoCommands()
		code, stdout, stderr := runCLI(commands, []string{arg})
		if code != 0 {
			t.Fatalf("%s exit code = %d, want 0", arg, code)
		}
		if stdout != cli.Usage(commands) {
			t.Fatalf("%s stdout = %q, want usage", arg, stdout)
		}
		if stderr != "" {
			t.Fatalf("%s stderr = %q, want empty", arg, stderr)
		}
	}
}

func TestRunUnknownCommandIsUsageError(t *testing.T) {
	commands := demoCommands()
	code, stdout, stderr := runCLI(commands, []string{"nope"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	want := "ERROR: Unknown command: nope\n\n" + cli.Usage(commands)
	if stderr != want {
		t.Fatalf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunDispatchesWithParsedFlagsAndPositionals(t *testing.T) {
	var called bool
	var app, unused string
	var appPresent, unusedPresent, jsonFlag bool
	var tags, positionals []string
	commands := []cli.Command{cli.NewCommand[dispatchOptions](cli.Definition[dispatchOptions]{
		Name:        "demo",
		Summary:     "Demo",
		Positionals: true,
		Run: func(options *dispatchOptions, ctx cli.Context) error {
			called = true
			var err error
			app, err = cli.Require("app", options.App)
			if err != nil {
				return err
			}
			appPresent = ctx.Has("app")
			if options.Unused != nil {
				unused = *options.Unused
				unusedPresent = true
			}
			jsonFlag = options.JSON
			tags = options.Tag
			positionals = ctx.Positionals
			return nil
		},
	})}

	code, stdout, stderr := runCLI(commands, []string{
		"demo", "--app", "zed", "--json", "--tag", "one", "--tag=two", "pos1", "pos2",
	})
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q, want clean success", code, stdout, stderr)
	}
	if !called {
		t.Fatal("command was not called")
	}
	if app != "zed" || !appPresent {
		t.Fatalf("app = %q, present = %v, want zed, true", app, appPresent)
	}
	if unused != "" || unusedPresent {
		t.Fatalf("unused = %q, present = %v, want empty, false", unused, unusedPresent)
	}
	if !jsonFlag {
		t.Fatal("json flag = false, want true")
	}
	if !reflect.DeepEqual(tags, []string{"one", "two"}) {
		t.Fatalf("tags = %v, want [one two]", tags)
	}
	if !reflect.DeepEqual(positionals, []string{"pos1", "pos2"}) {
		t.Fatalf("positionals = %v, want [pos1 pos2]", positionals)
	}
}

func TestRunAcceptsEqualsStringValue(t *testing.T) {
	var app string
	commands := []cli.Command{cli.NewCommand[requiredAppOptions](cli.Definition[requiredAppOptions]{
		Name: "demo",
		Run: func(options *requiredAppOptions, _ cli.Context) error {
			var err error
			app, err = cli.Require("app", options.App)
			return err
		},
	})}
	code, _, stderr := runCLI(commands, []string{"demo", "--app=zed"})
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q, want success", code, stderr)
	}
	if app != "zed" {
		t.Fatalf("app = %q, want zed", app)
	}
}

func TestRunTracksProvidedEmptyStringOption(t *testing.T) {
	var present bool
	var value string
	commands := []cli.Command{cli.NewCommand[requiredAppOptions](cli.Definition[requiredAppOptions]{
		Name: "demo",
		Run: func(options *requiredAppOptions, ctx cli.Context) error {
			present = ctx.Has("app")
			if options.App != nil {
				value = *options.App
			}
			return nil
		},
	})}
	code, _, stderr := runCLI(commands, []string{"demo", "--app="})
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q, want success", code, stderr)
	}
	if !present || value != "" {
		t.Fatalf("present = %v, value = %q, want true, empty", present, value)
	}
}

func TestRunMissingRequiredFlagIsUsageError(t *testing.T) {
	commands := []cli.Command{cli.NewCommand[requiredAppOptions](cli.Definition[requiredAppOptions]{
		Name: "demo",
		Run: func(options *requiredAppOptions, _ cli.Context) error {
			_, err := cli.Require("app", options.App)
			return err
		},
	})}
	code, stdout, stderr := runCLI(commands, []string{"demo"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if stderr != "ERROR: Missing required flag --app\n" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestRunEmptyRequiredFlagIsUsageError(t *testing.T) {
	commands := []cli.Command{cli.NewCommand[requiredAppOptions](cli.Definition[requiredAppOptions]{
		Name: "demo",
		Run: func(options *requiredAppOptions, _ cli.Context) error {
			_, err := cli.Require("app", options.App)
			return err
		},
	})}
	code, _, stderr := runCLI(commands, []string{"demo", "--app="})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "ERROR: Missing required flag --app\n" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestRunRejectsBadOptionsAsUsageErrors(t *testing.T) {
	base := []cli.Command{cli.NewCommand[badOptions](cli.Definition[badOptions]{
		Name: "demo",
		Run: func(options *badOptions, _ cli.Context) error {
			_, err := cli.Require("app", options.App)
			return err
		},
	})}
	cases := []struct {
		name string
		argv []string
		want string
	}{
		{"unknown option", []string{"demo", "--bogus"}, "ERROR: unknown option --bogus\n"},
		{"duplicate option", []string{"demo", "--app", "a", "--app", "b"}, "ERROR: Option --app was given more than once\n"},
		{"duplicate bool", []string{"demo", "--json", "--json", "--app", "a"}, "ERROR: Option --json was given more than once\n"},
		{"missing value", []string{"demo", "--app"}, "ERROR: missing value for option --app\n"},
		{"bool takes no value", []string{"demo", "--json=true", "--app", "a"}, "ERROR: option --json does not take a value\n"},
		{"unexpected positional", []string{"demo", "--app", "a", "extra"}, "ERROR: unexpected argument: extra\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(base, tc.argv)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty", stdout)
			}
			if stderr != tc.want {
				t.Fatalf("stderr = %q, want %q", stderr, tc.want)
			}
		})
	}
}

func TestRunDoubleDashEndsOptionParsing(t *testing.T) {
	var positionals []string
	commands := []cli.Command{cli.NewCommand[struct{}](cli.Definition[struct{}]{
		Name:        "pos",
		Summary:     "Positionals",
		Positionals: true,
		Run: func(_ *struct{}, ctx cli.Context) error {
			positionals = ctx.Positionals
			return nil
		},
	})}
	code, _, stderr := runCLI(commands, []string{"pos", "a", "--", "--flag", "b"})
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q, want success", code, stderr)
	}
	if !reflect.DeepEqual(positionals, []string{"a", "--flag", "b"}) {
		t.Fatalf("positionals = %v", positionals)
	}
}

func TestRunMapsGenericErrorToExit1(t *testing.T) {
	commands := []cli.Command{cli.NewCommand[struct{}](cli.Definition[struct{}]{
		Name: "demo",
		Run: func(_ *struct{}, _ cli.Context) error {
			return errors.New("boom")
		},
	})}
	code, stdout, stderr := runCLI(commands, []string{"demo"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if stderr != "ERROR: boom\n" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestRunUsageErrorFromCommandExits2(t *testing.T) {
	commands := []cli.Command{cli.NewCommand[struct{}](cli.Definition[struct{}]{
		Name: "demo",
		Run: func(_ *struct{}, _ cli.Context) error {
			return &cli.UsageError{Message: fmt.Sprintf("bad %s", "choice")}
		},
	})}
	code, _, stderr := runCLI(commands, []string{"demo"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "ERROR: bad choice\n" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestRunPositionalsNotAllowedByDefault(t *testing.T) {
	commands := []cli.Command{cli.NewCommand[struct{}](cli.Definition[struct{}]{
		Name: "demo",
		Run: func(_ *struct{}, _ cli.Context) error {
			return nil
		},
	})}
	code, _, stderr := runCLI(commands, []string{"demo", "--", "extra"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unexpected argument: extra") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestOnlyOptionsRejectsFirstUnexpectedFlag(t *testing.T) {
	commands := []cli.Command{cli.NewCommand[onlyOptions](cli.Definition[onlyOptions]{
		Name: "demo",
		Run: func(options *onlyOptions, ctx cli.Context) error {
			return ctx.OnlyOptions("cask read", "action", "app")
		},
	})}
	code, _, stderr := runCLI(commands, []string{"demo", "--app", "zed", "--zeta", "z", "--alpha", "a", "--json"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "ERROR: option --alpha is not valid for cask read\n" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestNewCommandPanicsOnInvalidOptions(t *testing.T) {
	type missingTag struct {
		App string
	}
	type unsupportedType struct {
		Count int `cli:"count"`
	}
	type duplicateTag struct {
		First  string `cli:"same"`
		Second string `cli:"same"`
	}
	cases := []struct {
		name string
		run  func()
	}{
		{"missing tag", func() { _ = cli.NewCommand[missingTag](cli.Definition[missingTag]{}) }},
		{"unsupported type", func() { _ = cli.NewCommand[unsupportedType](cli.Definition[unsupportedType]{}) }},
		{"duplicate tag", func() { _ = cli.NewCommand[duplicateTag](cli.Definition[duplicateTag]{}) }},
		{"non-struct", func() { _ = cli.NewCommand[string](cli.Definition[string]{}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			tc.run()
		})
	}
}
