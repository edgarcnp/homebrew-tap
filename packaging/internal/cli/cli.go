package cli

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
)

// Definition describes one typed command: its option field names come from
// cli struct tags on T and its handler receives the decoded options.
type Definition[T any] struct {
	Name        string
	Summary     string
	Positionals bool
	Run         func(options *T, ctx Context) error
}

// Command is one entry in the CLI table. Run receives the parsed options and
// positionals; a *UsageError maps to exit 2, any other error to exit 1.
type Command struct {
	Name    string
	Summary string
	prepare func(args []string) (*invocation, error)
}

// Context carries the per-invocation state shared by every command.
type Context struct {
	Positionals []string
	values      map[string]any
}

// Has reports whether the caller supplied the named option.
func (c Context) Has(name string) bool {
	_, ok := c.values[name]
	return ok
}

// OnlyOptions rejects any provided flag outside the allowed set for an action.
func (c Context) OnlyOptions(action string, allowed ...string) error {
	permitted := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		permitted[name] = true
	}
	unexpected := make([]string, 0)
	for name := range c.values {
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

// Require returns a required non-empty string option or a usage error.
func Require(name string, value *string) (string, error) {
	if value == nil || *value == "" {
		return "", &UsageError{Message: fmt.Sprintf("Missing required flag --%s", name)}
	}
	return *value, nil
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

type optionKind int

const (
	stringOption optionKind = iota
	stringPointerOption
	boolOption
	stringListOption
)

type optionSpec struct {
	name     string
	kind     optionKind
	multiple bool
	index    int
}

type invocation struct {
	values map[string]any
	run    func() error
}

// NewCommand binds a typed option struct to a command table entry. Option
// names come from each exported field's `cli` tag; supported field types are
// string, *string (presence tracked), bool and []string (repeatable).
func NewCommand[T any](definition Definition[T]) Command {
	specs := optionSpecs[T]()
	return Command{
		Name:    definition.Name,
		Summary: definition.Summary,
		prepare: func(args []string) (*invocation, error) {
			values, positionals, err := parseOptions(specs, definition.Positionals, args)
			if err != nil {
				return nil, err
			}
			options := bindOptions[T](values, specs)
			ctx := Context{Positionals: positionals, values: values}
			parsed := &invocation{values: values}
			if definition.Run != nil {
				parsed.run = func() error {
					return definition.Run(options, ctx)
				}
			}
			return parsed, nil
		},
	}
}

func optionSpecs[T any]() map[string]optionSpec {
	typ := reflect.TypeOf((*T)(nil)).Elem()
	if typ.Kind() != reflect.Struct {
		panic(fmt.Sprintf("cli: options type must be a struct, got %s", typ.Kind()))
	}
	specs := make(map[string]optionSpec)
	for index := 0; index < typ.NumField(); index++ {
		field := typ.Field(index)
		if field.PkgPath != "" {
			continue
		}
		name := field.Tag.Get("cli")
		if name == "-" {
			continue
		}
		if name == "" {
			panic(fmt.Sprintf("cli: field %s of %s has no cli tag", field.Name, typ.Name()))
		}
		if _, exists := specs[name]; exists {
			panic(fmt.Sprintf("cli: duplicate option --%s in %s", name, typ.Name()))
		}
		spec := optionSpec{name: name, index: index}
		switch field.Type {
		case reflect.TypeOf(""):
			spec.kind = stringOption
		case reflect.TypeOf((*string)(nil)):
			spec.kind = stringPointerOption
		case reflect.TypeOf(false):
			spec.kind = boolOption
		case reflect.TypeOf([]string(nil)):
			spec.kind = stringListOption
			spec.multiple = true
		default:
			panic(fmt.Sprintf("cli: option --%s has unsupported type %s", name, field.Type))
		}
		specs[name] = spec
	}
	return specs
}

func bindOptions[T any](values map[string]any, specs map[string]optionSpec) *T {
	target := new(T)
	elem := reflect.ValueOf(target).Elem()
	for name, value := range values {
		spec := specs[name]
		field := elem.Field(spec.index)
		switch spec.kind {
		case stringOption:
			field.SetString(value.(string))
		case stringPointerOption:
			pointer := reflect.New(field.Type().Elem())
			pointer.Elem().SetString(value.(string))
			field.Set(pointer)
		case boolOption:
			field.SetBool(value.(bool))
		case stringListOption:
			field.Set(reflect.ValueOf(value))
		}
	}
	return target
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
	var parsed *invocation
	var err error
	if command.prepare != nil {
		parsed, err = command.prepare(argv[1:])
	} else {
		parsed = &invocation{values: map[string]any{}}
	}
	if err != nil {
		return c.fail(err)
	}
	if parsed.run == nil {
		return c.fail(&UsageError{Message: fmt.Sprintf("command %s has no handler", name)})
	}
	if err := parsed.run(); err != nil {
		return c.failCommand(err, parsed)
	}
	return 0
}

func (c *CLI) failCommand(err error, parsed *invocation) int {
	var reported *ReportedError
	if errors.As(err, &reported) {
		return reported.Code
	}
	var verdict *FailureVerdict
	if c.policy != nil && c.policy.Classify != nil {
		verdict = c.policy.Classify(err)
	}
	if verdict != nil && verdict.Code != "" {
		if outputPath, present := rawStringOption(parsed.values, "failure-out"); present {
			if outputPath == "" {
				fmt.Fprintln(c.stderr, "ERROR: --failure-out must not be empty")
				return 2
			}
			if c.policy.WriteFragment != nil {
				if writeErr := c.policy.WriteFragment(outputPath, err, verdict); writeErr != nil {
					fmt.Fprintf(c.stderr, "ERROR: %s\n", writeErr.Error())
					return 1
				}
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

func rawStringOption(values map[string]any, name string) (string, bool) {
	value, ok := values[name]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func parseOptions(specs map[string]optionSpec, allowPositionals bool, args []string) (map[string]any, []string, error) {
	values := make(map[string]any)
	var positionals []string
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			for _, rest := range args[index+1:] {
				if !allowPositionals {
					return nil, nil, &UsageError{Message: fmt.Sprintf("unexpected argument: %s", rest)}
				}
				positionals = append(positionals, rest)
			}
			return values, positionals, nil
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			if !strings.HasPrefix(arg, "--") {
				return nil, nil, &UsageError{Message: fmt.Sprintf("unknown option %s", arg)}
			}
			body := arg[2:]
			name, value, hasValue := strings.Cut(body, "=")
			spec, ok := specs[name]
			if !ok {
				return nil, nil, &UsageError{Message: fmt.Sprintf("unknown option --%s", name)}
			}
			if _, duplicate := values[name]; duplicate && !spec.multiple {
				return nil, nil, &UsageError{Message: fmt.Sprintf("Option --%s was given more than once", name)}
			}
			switch spec.kind {
			case boolOption:
				if hasValue {
					return nil, nil, &UsageError{Message: fmt.Sprintf("option --%s does not take a value", name)}
				}
				values[name] = true
			case stringOption, stringPointerOption, stringListOption:
				if !hasValue {
					if index+1 >= len(args) {
						return nil, nil, &UsageError{Message: fmt.Sprintf("missing value for option --%s", name)}
					}
					index++
					value = args[index]
				}
				if spec.multiple {
					existing, _ := values[name].([]string)
					values[name] = append(existing, value)
				} else {
					values[name] = value
				}
			default:
				return nil, nil, &UsageError{Message: fmt.Sprintf("unknown option kind for --%s", name)}
			}
			continue
		}
		if !allowPositionals {
			return nil, nil, &UsageError{Message: fmt.Sprintf("unexpected argument: %s", arg)}
		}
		positionals = append(positionals, arg)
	}
	return values, positionals, nil
}
