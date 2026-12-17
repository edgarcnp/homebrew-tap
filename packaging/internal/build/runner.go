package build

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Runner executes external build tools with a token-free environment.
type Runner struct {
	Stdout io.Writer
	Stderr io.Writer
}

// CommandSpec is one external command invocation.
type CommandSpec struct {
	Name   string
	Args   []string
	Dir    string
	Env    map[string]string
	Stdout io.Writer
	Stderr io.Writer
}

func filteredEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		key := entry
		if index := strings.IndexByte(entry, '='); index >= 0 {
			key = entry[:index]
		}
		if key == "GH_TOKEN" || key == "GITHUB_TOKEN" {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func mergedEnv(environ []string, additions map[string]string) []string {
	if len(additions) == 0 {
		return filteredEnv(environ)
	}
	order := []string{}
	values := map[string]string{}
	for _, entry := range filteredEnv(environ) {
		key, value := entry, ""
		if index := strings.IndexByte(entry, '='); index >= 0 {
			key, value = entry[:index], entry[index+1:]
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = value
	}
	for key, value := range additions {
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = value
	}
	out := make([]string, 0, len(order))
	for _, key := range order {
		out = append(out, key+"="+values[key])
	}
	return out
}

func (r *Runner) stdout() io.Writer {
	if r != nil && r.Stdout != nil {
		return r.Stdout
	}
	return os.Stdout
}

func (r *Runner) stderr() io.Writer {
	if r != nil && r.Stderr != nil {
		return r.Stderr
	}
	return os.Stderr
}

func (r *Runner) command(ctx context.Context, spec CommandSpec, stdout, stderr io.Writer) *exec.Cmd {
	cmd := exec.CommandContext(ctx, spec.Name, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = mergedEnv(os.Environ(), spec.Env)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd
}

// Run executes a command, streaming its output.
func (r *Runner) Run(ctx context.Context, spec CommandSpec) error {
	stdout := spec.Stdout
	if stdout == nil {
		stdout = r.stdout()
	}
	stderr := spec.Stderr
	if stderr == nil {
		stderr = r.stderr()
	}
	return r.command(ctx, spec, stdout, stderr).Run()
}

// Output executes a command and returns its trimmed stdout.
func (r *Runner) Output(ctx context.Context, spec CommandSpec) (string, error) {
	var buffer bytes.Buffer
	stderr := spec.Stderr
	if stderr == nil {
		stderr = r.stderr()
	}
	if err := r.command(ctx, spec, &buffer, stderr).Run(); err != nil {
		return "", err
	}
	return strings.TrimRight(buffer.String(), "\r\n"), nil
}
