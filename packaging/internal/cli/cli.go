package cli

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// OptionKind is the value shape an option accepts on the command line.
type OptionKind int

const (
	StringOption OptionKind = iota
	BoolOption
)

// Option declares one flag: its value kind and whether it may be repeated.
type Option struct {
	Kind     OptionKind
	Multiple bool
}

// Command is one entry in the CLI table. Run receives the parsed flags and
// positionals; a *UsageError maps to exit 2, any other error to exit 1.
type Command struct {
	Name        string
	Summary     string
	Options     map[string]Option
	Positionals bool
	Run         func(*Flags, []string) error
}

// UsageError is a caller mistake: the CLI prefixes it with ERROR: and exits 2.
type UsageError struct {
	Message string
}

func (e *UsageError) Error() string { return e.Message }

// Usage marks this error as a caller-side usage error for lower layers that
// must classify it without importing the CLI package.
func (e *UsageError) Usage() bool { return true }

// ReportedError lets a command write its own diagnostic and pick the exit code.
type ReportedError struct {
	Code int
}

func (e *ReportedError) Error() string { return "" }

// FailureVerdict is a classified failure: the fragment code and exit status.
// An empty Code means a verdict with no fragment, such as not-ready (exit 8).
type FailureVerdict struct {
	Code     string
	ExitCode int
	Evidence map[string]string
}

// FailurePolicy maps errors to classified verdicts and optionally writes a
// --failure-out fragment for them.
type FailurePolicy struct {
	Classify      func(error) *FailureVerdict
	WriteFragment func(path string, err error, verdict *FailureVerdict) error
}

// Flags holds the parsed values of one command invocation.
type Flags struct {
	values map[string]any
}

func (f *Flags) Has(name string) bool {
	_, ok := f.values[name]
	return ok
}

// Str returns a required non-empty string option.
func (f *Flags) Str(name string) (string, error) {
	value, ok := f.values[name]
	if !ok {
		return "", &UsageError{Message: fmt.Sprintf("Missing required flag --%s", name)}
	}
	text, ok := value.(string)
	if !ok || text == "" {
		return "", &UsageError{Message: fmt.Sprintf("Missing required flag --%s", name)}
	}
	return text, nil
}

// OptStr returns an optional string option and whether it was supplied. An
// explicitly empty value is present.
func (f *Flags) OptStr(name string) (string, bool) {
	value, ok := f.values[name]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	return text, true
}

func (f *Flags) Bool(name string) bool {
	value, ok := f.values[name]
	if !ok {
		return false
	}
	flag, ok := value.(bool)
	return ok && flag
}

func (f *Flags) StrList(name string) []string {
	value, ok := f.values[name]
	if !ok {
		return nil
	}
	list, ok := value.([]string)
	if !ok {
		return nil
	}
	return append([]string(nil), list...)
}

// OnlyOptions rejects any provided flag outside the allowed set for an action.
func (f *Flags) OnlyOptions(action string, allowed ...string) error {
	permitted := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		permitted[name] = true
	}
	unexpected := make([]string, 0)
	for name := range f.values {
		if !permitted[name] {
			unexpected = append(unexpected, name)
		}
	}
	if len(unexpected) == 0 {
		return nil
	}
	sort.Strings(unexpected)
	return &UsageError{Message: fmt.Sprintf("option --%s is not valid for %s", unexpected[0], action)}
}

// CLI runs one command table against a pair of output writers.
type CLI struct {
	commands []Command
	stdout   io.Writer
	stderr   io.Writer
	policy   *FailurePolicy
}

func New(commands []Command, stdout, stderr io.Writer) *CLI {
	return &CLI{commands: commands, stdout: stdout, stderr: stderr}
}

// SetFailurePolicy installs the classified-failure policy.
func (c *CLI) SetFailurePolicy(policy *FailurePolicy) {
	c.policy = policy
}

// Usage renders the top-level help: one line per command in registration order.
func Usage(commands []Command) string {
	var out strings.Builder
	out.WriteString("tapbuild <command> [flags]\n\nCommands:\n")
	for _, command := range commands {
		fmt.Fprintf(&out, "  %-18s %s\n", command.Name, command.Summary)
	}
	return out.String()
}

func (c *CLI) Run(argv []string) int {
	if len(argv) == 0 {
		fmt.Fprint(c.stdout, Usage(c.commands))
		return 2
	}
	if argv[0] == "--help" || argv[0] == "-h" {
		fmt.Fprint(c.stdout, Usage(c.commands))
		return 0
	}
	name := argv[0]
	var command *Command
	for index := range c.commands {
		if c.commands[index].Name == name {
			command = &c.commands[index]
			break
		}
	}
	if command == nil {
		fmt.Fprintf(c.stderr, "ERROR: Unknown command: %s\n\n%s", name, Usage(c.commands))
		return 2
	}
	flags, positionals, err := parseOptions(*command, argv[1:])
	if err != nil {
		return c.fail(err)
	}
	if command.Run == nil {
		return c.fail(&UsageError{Message: fmt.Sprintf("command %s has no handler", name)})
	}
	if err := command.Run(flags, positionals); err != nil {
		return c.failCommand(err, flags)
	}
	return 0
}

func (c *CLI) failCommand(err error, flags *Flags) int {
	var reported *ReportedError
	if errors.As(err, &reported) {
		return reported.Code
	}
	var verdict *FailureVerdict
	if c.policy != nil && c.policy.Classify != nil {
		verdict = c.policy.Classify(err)
	}
	if verdict != nil && verdict.Code != "" {
		if outputPath, present := flags.OptStr("failure-out"); present && c.policy.WriteFragment != nil {
			if writeErr := c.policy.WriteFragment(outputPath, err, verdict); writeErr != nil {
				fmt.Fprintf(c.stderr, "ERROR: %s\n", writeErr.Error())
				return 1
			}
		}
	}
	fmt.Fprintf(c.stderr, "ERROR: %s\n", err.Error())
	var usageErr *UsageError
	if errors.As(err, &usageErr) {
		return 2
	}
	if verdict != nil {
		return verdict.ExitCode
	}
	return 1
}

func (c *CLI) fail(err error) int {
	fmt.Fprintf(c.stderr, "ERROR: %s\n", err.Error())
	var usageErr *UsageError
	if errors.As(err, &usageErr) {
		return 2
	}
	return 1
}

func parseOptions(command Command, args []string) (*Flags, []string, error) {
	flags := &Flags{values: make(map[string]any)}
	var positionals []string
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			for _, rest := range args[index+1:] {
				if !command.Positionals {
					return nil, nil, &UsageError{Message: fmt.Sprintf("unexpected argument: %s", rest)}
				}
				positionals = append(positionals, rest)
			}
			return flags, positionals, nil
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			if !strings.HasPrefix(arg, "--") {
				return nil, nil, &UsageError{Message: fmt.Sprintf("unknown option %s", arg)}
			}
			body := arg[2:]
			name, value, hasValue := strings.Cut(body, "=")
			spec, ok := command.Options[name]
			if !ok {
				return nil, nil, &UsageError{Message: fmt.Sprintf("unknown option --%s", name)}
			}
			if _, duplicate := flags.values[name]; duplicate && !spec.Multiple {
				return nil, nil, &UsageError{Message: fmt.Sprintf("Option --%s was given more than once", name)}
			}
			switch spec.Kind {
			case BoolOption:
				if hasValue {
					return nil, nil, &UsageError{Message: fmt.Sprintf("option --%s does not take a value", name)}
				}
				flags.values[name] = true
			case StringOption:
				if !hasValue {
					if index+1 >= len(args) {
						return nil, nil, &UsageError{Message: fmt.Sprintf("missing value for option --%s", name)}
					}
					index++
					value = args[index]
				}
				if spec.Multiple {
					existing, _ := flags.values[name].([]string)
					flags.values[name] = append(existing, value)
				} else {
					flags.values[name] = value
				}
			default:
				return nil, nil, &UsageError{Message: fmt.Sprintf("unknown option kind for --%s", name)}
			}
			continue
		}
		if !command.Positionals {
			return nil, nil, &UsageError{Message: fmt.Sprintf("unexpected argument: %s", arg)}
		}
		positionals = append(positionals, arg)
	}
	return flags, positionals, nil
}
