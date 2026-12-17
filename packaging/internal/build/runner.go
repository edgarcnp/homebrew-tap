package build

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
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

func mergedEnv(environ []string, additions map[string]string) []string {
	if len(additions) == 0 {
		return guard.TokenFreeEnv(environ)
	}
	order := []string{}
	values := map[string]string{}
	for _, entry := range guard.TokenFreeEnv(environ) {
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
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
