package contract

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

var tapbuildBin string

func repoRoot(t *testing.T) string {
	t.Helper()
	return testutil.RepoRoot(t)
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tapbuild-scripts-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	module, err := filepath.Abs("../..")
	if err == nil {
		cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "tapbuild"), "./cmd/tapbuild")
		cmd.Dir = module
		out, buildErr := cmd.CombinedOutput()
		if buildErr != nil {
			fmt.Fprintf(os.Stderr, "build tapbuild: %v\n%s\n", buildErr, out)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		tapbuildBin = filepath.Join(dir, "tapbuild")
	} else {
		fmt.Fprintln(os.Stderr, err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	status int
	stdout string
	stderr string
}

func runCommand(t *testing.T, name string, args []string, env []string) result {
	t.Helper()
	cmd := exec.Command(name, args...)
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	status := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			status = exitErr.ExitCode()
		} else {
			t.Fatalf("run %s: %v", name, err)
		}
	}
	return result{status: status, stdout: stdout.String(), stderr: stderr.String()}
}

func runScript(t *testing.T, script string, args []string, env []string) result {
	t.Helper()
	return runCommand(t, "bash", append([]string{script}, args...), env)
}

func runTapbuild(t *testing.T, args []string, env []string) result {
	t.Helper()
	return runCommand(t, tapbuildBin, args, env)
}

func withEnv(env []string, pairs ...string) []string {
	out := append([]string{}, env...)
	out = append(out, pairs...)
	return out
}
