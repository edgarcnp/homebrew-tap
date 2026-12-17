package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const eventUUID = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"

var (
	finishedAtPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)
	uuidV4Pattern     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

func TestReportCommandWritesReportAndPublicCopy(t *testing.T) {
	tmp := t.TempDir()
	output := filepath.Join(tmp, "run-report.json")
	public := filepath.Join(tmp, "run-report-public.json")
	code, stdout, stderr := runCommand(t,
		"report",
		"--app", "zed",
		"--phase", "failed",
		"--stage", "build",
		"--code", "BUILD_FAILED",
		"--message", "build failed",
		"--run-id", "42",
		"--run-attempt", "2",
		"--event-id", eventUUID,
		"--request-id", "req-123",
		"--resolved-version", "1.33.0",
		"--cask-version", "1.32.0",
		"--evidence", "reason=test",
		"--output", output,
		"--public-output", public,
	)
	if code != 0 || stderr != "" || stdout != output+"\n" {
		t.Fatalf("report = (%d, %q, %q)", code, stdout, stderr)
	}
	var record map[string]any
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record["event_id"] != eventUUID || record["request_id"] != "req-123" || record["app"] != "zed" {
		t.Errorf("identity fields = %v", record)
	}
	if record["phase"] != "failed" || record["stage"] != "build" || record["message"] != "build failed" {
		t.Errorf("phase fields = %v", record)
	}
	if record["run_id"] != float64(42) || record["run_attempt"] != float64(2) {
		t.Errorf("run fields = %v", record)
	}
	if record["resolved_version"] != "1.33.0" || record["cask_version"] != "1.32.0" {
		t.Errorf("version fields = %v", record)
	}
	if record["code"] != "BUILD_FAILED" || record["class"] != "permanent" || record["retryable"] != false {
		t.Errorf("failure fields = %v", record)
	}
	evidence, ok := record["evidence"].(map[string]any)
	if !ok || evidence["reason"] != "test" {
		t.Errorf("evidence = %v", record["evidence"])
	}
	finished, _ := record["finished_at"].(string)
	if !finishedAtPattern.MatchString(finished) {
		t.Errorf("finished_at = %q", finished)
	}

	publicData, err := os.ReadFile(public)
	if err != nil {
		t.Fatal(err)
	}
	var publicRecord map[string]any
	if err := json.Unmarshal(publicData, &publicRecord); err != nil {
		t.Fatal(err)
	}
	if publicRecord["request_id"] != nil {
		t.Errorf("public request_id = %v, want nil", publicRecord["request_id"])
	}
	if publicRecord["event_id"] != eventUUID {
		t.Errorf("public event_id = %v", publicRecord["event_id"])
	}
}

func TestReportCommandMintsEventIDAndHandlesSkipped(t *testing.T) {
	tmp := t.TempDir()
	output := filepath.Join(tmp, "skipped.json")
	code, stdout, stderr := runCommand(t,
		"report",
		"--app", "vscode",
		"--phase", "skipped",
		"--stage", "detect",
		"--reason", "not-ready",
		"--message", "not-ready",
		"--run-id", "1",
		"--run-attempt", "1",
		"--output", output,
	)
	if code != 0 || stderr != "" || stdout != output+"\n" {
		t.Fatalf("skipped report = (%d, %q, %q)", code, stdout, stderr)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	eventID, _ := record["event_id"].(string)
	if !uuidV4Pattern.MatchString(eventID) {
		t.Errorf("minted event_id = %q", eventID)
	}
	if record["reason"] != "not-ready" {
		t.Errorf("reason = %v", record["reason"])
	}
	if _, present := record["code"]; present {
		t.Errorf("skipped report carries code: %v", record)
	}
}

func TestReportCommandValidation(t *testing.T) {
	tmp := t.TempDir()
	output := filepath.Join(tmp, "report.json")
	base := []string{
		"report",
		"--app", "vscode",
		"--phase", "succeeded",
		"--stage", "detect",
		"--message", "done",
		"--run-id", "1",
		"--run-attempt", "1",
		"--output", output,
	}
	replace := func(args []string, flag, value string) []string {
		out := append([]string(nil), args...)
		for index := range out {
			if out[index] == flag && index+1 < len(out) {
				out[index+1] = value
			}
		}
		return out
	}
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{
			name: "bad phase",
			args: replace(base, "--phase", "bogus"),
			code: 2,
			want: "ERROR: --phase must be one of accepted, succeeded, failed, skipped\n",
		},
		{
			name: "failed without code",
			args: replace(base, "--phase", "failed"),
			code: 2,
			want: "ERROR: --phase failed needs --code\n",
		},
		{
			name: "succeeded with code",
			args: append(append([]string(nil), base...), "--code", "BUILD_FAILED"),
			code: 2,
			want: "ERROR: --phase succeeded carries no --code\n",
		},
		{
			name: "bad code",
			args: append(append([]string(nil), replace(base, "--phase", "failed")...), "--code", "NOPE"),
			code: 2,
			want: "ERROR: --code must be one of ",
		},
		{
			name: "bad reason",
			args: append(append([]string(nil), replace(base, "--phase", "skipped")...), "--reason", "bogus"),
			code: 2,
			want: "ERROR: --reason must be one of not-ready\n",
		},
		{
			name: "reason on failed",
			args: append(append([]string(nil), replace(base, "--phase", "failed")...), "--code", "BUILD_FAILED", "--reason", "not-ready"),
			code: 2,
			want: "ERROR: --phase failed carries no --reason\n",
		},
		{
			name: "bad run id",
			args: replace(base, "--run-id", "latest"),
			code: 2,
			want: "ERROR: --run-id must be a positive run number, got \"latest\"\n",
		},
		{
			name: "bad run attempt",
			args: replace(base, "--run-attempt", "0"),
			code: 2,
			want: "ERROR: --run-attempt must be a positive attempt number, got \"0\"\n",
		},
		{
			name: "duplicate evidence",
			args: append(append([]string(nil), base...), "--evidence", "attempts=1", "--evidence", "attempts=2"),
			code: 2,
			want: "ERROR: Duplicate --evidence key attempts\n",
		},
		{
			name: "malformed evidence",
			args: append(append([]string(nil), base...), "--evidence", "nope"),
			code: 2,
			want: "ERROR: --evidence must be key=value, got \"nope\"\n",
		},
		{
			name: "bad evidence key",
			args: append(append([]string(nil), base...), "--evidence", "Bad-Key=1"),
			code: 2,
			want: "ERROR: --evidence key must be snake_case, got \"Bad-Key\"\n",
		},
		{
			name: "public output same as output",
			args: append(append([]string(nil), base...), "--public-output", output),
			code: 2,
			want: "ERROR: --public-output must differ from --output\n",
		},
		{
			name: "empty public output",
			args: append(append([]string(nil), base...), "--public-output", ""),
			code: 2,
			want: "ERROR: --public-output must not be empty\n",
		},
		{
			name: "invalid app",
			args: replace(base, "--app", "VSCode"),
			code: 1,
			want: "ERROR: Invalid report app: VSCode\n",
		},
	}
	for _, tc := range cases {
		code, stdout, stderr := runCommand(t, tc.args...)
		if code != tc.code || stdout != "" || !strings.HasPrefix(stderr, tc.want) {
			t.Errorf("%s = (%d, %q, %q), want code %d prefix %q", tc.name, code, stdout, stderr, tc.code, tc.want)
		}
	}
}

func writeRetryFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	recordDir := filepath.Join(dir, "run-report-vscode")
	if err := os.MkdirAll(recordDir, 0o755); err != nil {
		t.Fatal(err)
	}
	record := `{"event_id":"3f2504e0-4f89-41d3-9a0c-0305e82c3301","request_id":null,"app":"vscode","phase":"failed","run_id":42,"run_attempt":1,"stage":"detect","message":"boom","resolved_version":"1.0.0","cask_version":"1.0.0","finished_at":"2026-10-07T00:00:00.000Z","code":"UPSTREAM_UNAVAILABLE","class":"transient","retryable":true,"retry_after_seconds":60}`
	if err := os.WriteFile(filepath.Join(recordDir, "run-report-public.json"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRetryPlanCommand(t *testing.T) {
	dir := writeRetryFixture(t)
	cases := []struct {
		name         string
		attempt      string
		conclusion   string
		retry        bool
		action       any
		reason       string
		delaySeconds float64
	}{
		{name: "retryable", attempt: "1", conclusion: "failure", retry: true, action: "rerun-failed-jobs", reason: "retryable", delaySeconds: 60},
		{name: "budget", attempt: "2", conclusion: "failure", retry: false, action: nil, reason: "budget", delaySeconds: 0},
		{name: "timed out", attempt: "1", conclusion: "timed_out", retry: true, action: "rerun", reason: "retryable", delaySeconds: 0},
	}
	for _, tc := range cases {
		code, stdout, stderr := runCommand(t, "retry-plan", "--reports-dir", dir, "--attempt", tc.attempt, "--conclusion", tc.conclusion)
		if code != 0 || stderr != "" {
			t.Fatalf("%s = (%d, %q, %q)", tc.name, code, stdout, stderr)
		}
		var plan map[string]any
		if err := json.Unmarshal([]byte(stdout), &plan); err != nil {
			t.Fatalf("%s plan %q: %v", tc.name, stdout, err)
		}
		if plan["retry"] != tc.retry || plan["action"] != tc.action || plan["reason"] != tc.reason || plan["delay_seconds"] != tc.delaySeconds {
			t.Errorf("%s plan = %v", tc.name, plan)
		}
		if plan["max_attempts"] != float64(2) {
			t.Errorf("%s max_attempts = %v", tc.name, plan["max_attempts"])
		}
		items, ok := plan["items"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("%s items = %v", tc.name, plan["items"])
		}
		item, _ := items[0].(map[string]any)
		if item["app"] != "vscode" || item["code"] != "UPSTREAM_UNAVAILABLE" || item["class"] != "transient" || item["retryable"] != true {
			t.Errorf("%s item = %v", tc.name, item)
		}
	}

	code, stdout, stderr := runCommand(t, "retry-plan", "--reports-dir", dir, "--attempt", "1", "--conclusion", "cancelled")
	if code != 2 || stdout != "" || stderr != "ERROR: --conclusion must be one of failure, timed_out\n" {
		t.Errorf("bad conclusion = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "retry-plan", "--reports-dir", dir, "--attempt", "0", "--conclusion", "failure")
	if code != 2 || stdout != "" || stderr != "ERROR: --attempt must be a positive attempt number, got \"0\"\n" {
		t.Errorf("bad attempt = (%d, %q, %q)", code, stdout, stderr)
	}
	missing := filepath.Join(t.TempDir(), "absent")
	code, stdout, stderr = runCommand(t, "retry-plan", "--reports-dir", missing, "--attempt", "1", "--conclusion", "failure")
	if code != 1 || stdout != "" || stderr != "ERROR: Reports directory does not exist: "+missing+"\n" {
		t.Errorf("missing dir = (%d, %q, %q)", code, stdout, stderr)
	}

	broken := t.TempDir()
	if err := os.MkdirAll(filepath.Join(broken, "run-report-bad"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "run-report-bad", "run-report-public.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCommand(t, "retry-plan", "--reports-dir", broken, "--attempt", "1", "--conclusion", "failure")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "ERROR: ") {
		t.Errorf("malformed report = (%d, %q, %q)", code, stdout, stderr)
	}
}
