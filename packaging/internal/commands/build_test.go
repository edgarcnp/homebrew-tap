package commands

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/build"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

func TestBuildCommandValidationAndFragment(t *testing.T) {
	dir := t.TempDir()
	fragment := dir + "/fragment.json"

	code, stdout, stderr := runCommand(t, "build", "--app", "nope", "--failure-out", fragment)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "Unknown app") {
		t.Errorf("unknown app = (%d, %q, %q)", code, stdout, stderr)
	}
	parsed := readFragment(t, fragment)
	if parsed["code"] != "DESCRIPTOR_INVALID" || !strings.Contains(parsed["message"].(string), "Unknown app") {
		t.Errorf("fragment = %v", parsed)
	}

	code, _, stderr = runCommand(t, "build", "--app", fontApp)
	if code != 1 || !strings.Contains(stderr, "it has no AppImage build") {
		t.Errorf("font app = (%d, %q)", code, stderr)
	}

	code, _, stderr = runCommand(t, "build")
	if code != 2 || !strings.Contains(stderr, "Missing required flag --app") {
		t.Errorf("missing app = (%d, %q)", code, stderr)
	}

	code, _, stderr = runCommand(t, "build", "--app", "zed", "--bogus")
	if code != 2 || !strings.Contains(stderr, "unknown option --bogus") {
		t.Errorf("unknown option = (%d, %q)", code, stderr)
	}

	envFragment := filepath.Join(dir, "env-fragment.json")
	t.Setenv("TAPBUILD_FAILURE_OUT", envFragment)
	code, _, _ = runCommand(t, "build", "--app", "nope")
	if code != 1 {
		t.Errorf("env fragment exit = %d", code)
	}
	envParsed := readFragment(t, envFragment)
	if envParsed["code"] != "DESCRIPTOR_INVALID" {
		t.Errorf("env fragment = %v", envParsed)
	}
}

func TestClassifyFailureBuildErrors(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{&build.ArtifactMissingError{Message: "missing"}, "ARTIFACT_MISSING"},
		{&build.SmokeFailedError{Message: "smoke"}, "SMOKE_FAILED"},
		{&build.MissingPayloadLibError{Message: "libs"}, "MISSING_PAYLOAD_LIB"},
		{fmt.Errorf("wrapped: %w", &build.SmokeFailedError{Message: "smoke"}), "SMOKE_FAILED"},
	}
	for _, tc := range cases {
		verdict := ClassifyFailure(tc.err)
		if verdict == nil || string(verdict.Code) != tc.code || verdict.ExitCode != 1 {
			t.Errorf("verdict for %T = %+v", tc.err, verdict)
		}
	}
}

func TestClassifiedFailureUsesFailureMessageForFragment(t *testing.T) {
	fragment := filepath.Join(t.TempDir(), "fragment.json")
	var stdout, stderr bytes.Buffer
	type boomOptions struct {
		FailureOut *string `cli:"failure-out"`
	}
	runner := cli.New([]cli.Command{cli.NewCommand[boomOptions](cli.Definition[boomOptions]{
		Name:    "boom",
		Summary: "classified failure",
		Run: func(_ *boomOptions, _ cli.Context) error {
			return &guard.GuardViolationError{Message: "full diagnostic", Fragment: "short fragment"}
		},
	})}, &stdout, &stderr)
	runner.SetFailurePolicy(NewFailurePolicy())
	code := runner.Run([]string{"boom", "--failure-out", fragment})
	if code != 4 || !strings.Contains(stderr.String(), "full diagnostic") {
		t.Errorf("run = (%d, %q)", code, stderr.String())
	}
	parsed := readFragment(t, fragment)
	if parsed["message"] != "short fragment" {
		t.Errorf("fragment message = %v", parsed["message"])
	}
	stdout.Reset()
	stderr.Reset()
	code = runner.Run([]string{"boom", "--failure-out", ""})
	if code != 2 || !strings.Contains(stderr.String(), "--failure-out must not be empty") {
		t.Errorf("empty failure-out = (%d, %q)", code, stderr.String())
	}
}
