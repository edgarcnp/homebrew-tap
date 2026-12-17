package scripts

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var fbrBin string

func moduleRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fbr-scripts-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	module, err := filepath.Abs("../..")
	if err == nil {
		cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "fbr"), "./cmd/fbr")
		cmd.Dir = module
		out, buildErr := cmd.CombinedOutput()
		if buildErr != nil {
			fmt.Fprintf(os.Stderr, "build fbr: %v\n%s\n", buildErr, out)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		fbrBin = filepath.Join(dir, "fbr")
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

func runScript(t *testing.T, script string, args []string, env []string) result {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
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
			t.Fatalf("run %s: %v", script, err)
		}
	}
	return result{status: status, stdout: stdout.String(), stderr: stderr.String()}
}

func withEnv(env []string, pairs ...string) []string {
	out := append([]string{}, env...)
	out = append(out, pairs...)
	return out
}
