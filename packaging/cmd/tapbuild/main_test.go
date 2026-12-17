package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	return testutil.RepoRoot(t)
}

func TestRunNoArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.HasPrefix(stdout.String(), "tapbuild <command> [flags]\n") {
		t.Fatalf("stdout = %q, want usage", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestRunHelp(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{arg}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("%s exit code = %d, want 0", arg, code)
		}
		if !strings.HasPrefix(stdout.String(), "tapbuild <command> [flags]\n") {
			t.Fatalf("%s stdout = %q, want usage", arg, stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("%s stderr = %q, want empty", arg, stderr.String())
		}
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	if !strings.HasPrefix(stderr.String(), "ERROR: Unknown command: nope\n\n") {
		t.Fatalf("stderr = %q, want unknown-command error with usage", stderr.String())
	}
	if !strings.Contains(stderr.String(), "Commands:") {
		t.Fatalf("stderr = %q, want usage", stderr.String())
	}
}

func TestRunDescriptorFailureOut(t *testing.T) {
	t.Setenv("TAPBUILD_REPO_ROOT", repoRoot(t))
	fragment := filepath.Join(t.TempDir(), "fragment.json")
	var stdout, stderr bytes.Buffer
	code := run([]string{"descriptor", "--app", "no-such-app", "--failure-out", fragment}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	if stderr.String() != "ERROR: Unknown app \"no-such-app\" (no packaging/apps or packaging/fonts entry)\n" {
		t.Fatalf("stderr = %q", stderr.String())
	}
	data, err := os.ReadFile(fragment)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"code":"DESCRIPTOR_INVALID","message":"Unknown app \"no-such-app\" (no packaging/apps or packaging/fonts entry)"}`+"\n" {
		t.Fatalf("fragment = %s", data)
	}
}

func TestRunUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"list-apps", "--bogus"}, &stdout, &stderr)
	if code != 2 || stdout.Len() != 0 || stderr.String() != "ERROR: unknown option --bogus\n" {
		t.Fatalf("run = (%d, %q, %q)", code, stdout.String(), stderr.String())
	}
}
