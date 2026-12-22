package retry_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/retry"
)

const eventID = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"

type overrides struct {
	app        string
	phase      string
	attempt    int
	code       string
	class      string
	retryable  *bool
	stage      string
	message    string
	resolved   any
	cask       any
	retryAfter any
	evidence   map[string]string
}

func boolPtr(v bool) *bool { return &v }

func writeRecord(t *testing.T, dir, subdir string, o overrides) string {
	t.Helper()
	app := o.app
	if app == "" {
		app = "vscode"
	}
	phase := o.phase
	if phase == "" {
		phase = "failed"
	}
	attempt := o.attempt
	if attempt == 0 {
		attempt = 1
	}
	stage := o.stage
	if stage == "" {
		stage = "detect"
	}
	message := o.message
	if message == "" {
		message = "boom"
	}
	resolved := any("1.0.0")
	if o.resolved != nil {
		resolved = o.resolved
	}
	cask := any("1.0.0")
	if o.cask != nil {
		cask = o.cask
	}
	record := map[string]any{
		"event_id":         eventID,
		"request_id":       nil,
		"app":              app,
		"phase":            phase,
		"run_id":           42,
		"run_attempt":      attempt,
		"stage":            stage,
		"message":          message,
		"resolved_version": resolved,
		"cask_version":     cask,
		"finished_at":      "2026-10-07T00:00:00.000Z",
	}
	if phase == "failed" {
		code := o.code
		if code == "" {
			code = "UNCLASSIFIED"
		}
		class := o.class
		if class == "" {
			class = "infra"
		}
		retryable := true
		if o.retryable != nil {
			retryable = *o.retryable
		}
		record["code"] = code
		record["class"] = class
		record["retryable"] = retryable
		if o.retryAfter == nil {
			record["retry_after_seconds"] = nil
		} else {
			record["retry_after_seconds"] = o.retryAfter
		}
	}
	if o.evidence != nil {
		record["evidence"] = o.evidence
	}
	file := filepath.Join(dir, subdir, retry.ReportFileName)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func readPlan(t *testing.T, dir string, attempt int64, conclusion string) retry.RetryPlan {
	t.Helper()
	plan, err := retry.ReadRetryPlan(dir, attempt, conclusion, nil)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestBuildFailureRetriesOnceThenWaitsForHuman(t *testing.T) {
	dir := t.TempDir()
	eventIDValue := eventID
	record, err := report.BuildReport(report.ReportInput{
		App:        "opencode-desktop",
		RunID:      50285971612,
		RunAttempt: 1,
		Phase:      "failed",
		Stage:      "build",
		Code:       "BUILD_FAILED",
		Message:    "build command failed on amd64; see the run log",
		EventID:    &eventIDValue,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "run-report-opencode-desktop", retry.ReportFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := report.WritePublicReport(path, record); err != nil {
		t.Fatal(err)
	}
	first := readPlan(t, dir, 1, "failure")
	if !first.Retry || first.Action == nil || *first.Action != "rerun-failed-jobs" || first.Reason != "retryable" || len(first.Items) != 1 || !first.Items[0].Retryable || first.Items[0].Class != "transient" {
		t.Errorf("first attempt plan = %+v", first)
	}
	second := readPlan(t, dir, 2, "failure")
	if second.Retry || second.Action != nil || second.Reason != "budget" {
		t.Errorf("second attempt plan = %+v", second)
	}
}

func TestRetryPlans(t *testing.T) {
	t.Run("retryable after delay", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{code: "UPSTREAM_UNAVAILABLE", class: "transient", retryAfter: 60})
		plan := readPlan(t, dir, 1, "failure")
		if !plan.Retry || plan.Action == nil || *plan.Action != "rerun-failed-jobs" || plan.Reason != "retryable" || plan.DelaySeconds != 60 || plan.Attempt != 1 || plan.MaxAttempts != retry.MaxAttempts || len(plan.Items) != 1 || plan.Items[0].Code != "UPSTREAM_UNAVAILABLE" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("terminal holds", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{code: "UPDATER_RESIDUAL", class: "permanent", retryable: boolPtr(false)})
		plan := readPlan(t, dir, 1, "failure")
		if plan.Retry || plan.Action != nil || plan.Reason != "terminal" || plan.Items[0].Retryable {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("one terminal holds whole run", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{})
		writeRecord(t, dir, "run-report-firefox", overrides{app: "firefox", code: "UPDATER_RESIDUAL", class: "permanent", retryable: boolPtr(false)})
		plan := readPlan(t, dir, 1, "failure")
		if plan.Retry || plan.Reason != "terminal" || len(plan.Items) != 2 {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("timed out restarts whole run", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{})
		plan := readPlan(t, dir, 1, "timed_out")
		if !plan.Retry || plan.Action == nil || *plan.Action != "rerun" || plan.Reason != "retryable" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("timed out no record", func(t *testing.T) {
		dir := t.TempDir()
		plan := readPlan(t, dir, 1, "timed_out")
		if !plan.Retry || plan.Action == nil || *plan.Action != "rerun" || plan.Reason != "infra" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("budget cap", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{})
		plan := readPlan(t, dir, 2, "failure")
		if plan.Retry || plan.Action != nil || plan.Reason != "budget" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("terminal preferred on last attempt", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{code: "UPDATER_RESIDUAL", class: "permanent", retryable: boolPtr(false)})
		plan := readPlan(t, dir, 2, "failure")
		if plan.Reason != "terminal" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("no record is infra", func(t *testing.T) {
		dir := t.TempDir()
		plan := readPlan(t, dir, 1, "failure")
		if !plan.Retry || plan.Action == nil || *plan.Action != "rerun-failed-jobs" || plan.Reason != "infra" || plan.DelaySeconds != 0 || len(plan.Items) != 0 {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("no record budget spent", func(t *testing.T) {
		dir := t.TempDir()
		plan := readPlan(t, dir, 2, "failure")
		if plan.Retry || plan.Reason != "budget" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("only failed records act", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{phase: "succeeded"})
		writeRecord(t, dir, "run-report-firefox", overrides{app: "firefox", phase: "skipped", message: "not-ready: upstream publishes 1.0.0; requested 1.1.0"})
		writeRecord(t, dir, "run-report-gitcomet", overrides{app: "gitcomet"})
		plan := readPlan(t, dir, 1, "failure")
		if !plan.Retry || plan.Reason != "retryable" || len(plan.Items) != 1 || plan.Items[0].App != "gitcomet" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("largest Retry-After capped", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{retryAfter: 60, evidence: map[string]string{"retry_after_seconds": "120"}})
		writeRecord(t, dir, "run-report-firefox", overrides{app: "firefox", evidence: map[string]string{"retry_after_seconds": "900"}})
		plan := readPlan(t, dir, 1, "failure")
		if plan.DelaySeconds != retry.RetryDelayCapSeconds {
			t.Errorf("delay = %d", plan.DelaySeconds)
		}
	})
	t.Run("unparsable Retry-After ignored", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{evidence: map[string]string{"retry_after_seconds": "soon"}})
		plan := readPlan(t, dir, 1, "failure")
		if plan.DelaySeconds != 0 {
			t.Errorf("delay = %d", plan.DelaySeconds)
		}
	})
	t.Run("latest attempt wins", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode/attempt-1", overrides{attempt: 1})
		writeRecord(t, dir, "run-report-vscode/attempt-2", overrides{attempt: 2, code: "UPDATER_RESIDUAL", class: "permanent", retryable: boolPtr(false)})
		plan := readPlan(t, dir, 1, "failure")
		if len(plan.Items) != 1 || plan.Items[0].Code != "UPDATER_RESIDUAL" || plan.Reason != "terminal" {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("later success clears earlier failure", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode/attempt-1", overrides{attempt: 1})
		writeRecord(t, dir, "run-report-vscode/attempt-2", overrides{attempt: 2, phase: "succeeded"})
		writeRecord(t, dir, "run-report-firefox", overrides{app: "firefox"})
		plan := readPlan(t, dir, 1, "failure")
		if len(plan.Items) != 1 || plan.Items[0].App != "firefox" {
			t.Errorf("plan = %+v", plan)
		}
	})
}

func TestMalformedRecords(t *testing.T) {
	t.Run("not json", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "run-report-vscode", retry.ReportFileName)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("trailing data", func(t *testing.T) {
		dir := t.TempDir()
		file := writeRecord(t, dir, "run-report-vscode", overrides{})
		data, _ := os.ReadFile(file)
		if err := os.WriteFile(file, append(data, []byte(" {}")...), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "trailing data") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("missing retryable", func(t *testing.T) {
		dir := t.TempDir()
		file := writeRecord(t, dir, "run-report-vscode", overrides{})
		data, _ := os.ReadFile(file)
		var record map[string]any
		_ = json.Unmarshal(data, &record)
		delete(record, "retryable")
		encoded, _ := json.Marshal(record)
		_ = os.WriteFile(file, encoded, 0o600)
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "boolean retryable") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("unknown stage", func(t *testing.T) {
		dir := t.TempDir()
		file := writeRecord(t, dir, "run-report-vscode", overrides{stage: "finished"})
		data, _ := os.ReadFile(file)
		var record map[string]any
		_ = json.Unmarshal(data, &record)
		record["stage"] = "finished"
		encoded, _ := json.Marshal(record)
		_ = os.WriteFile(file, encoded, 0o600)
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "unknown report stage finished") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("oversized message", func(t *testing.T) {
		dir := t.TempDir()
		file := writeRecord(t, dir, "run-report-vscode", overrides{message: strings.Repeat("a", 2049)})
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "message is 2049 bytes") {
			t.Errorf("error = %v", err)
		}
		_ = file
	})
	t.Run("unknown phase", func(t *testing.T) {
		dir := t.TempDir()
		file := writeRecord(t, dir, "run-report-vscode", overrides{})
		data, _ := os.ReadFile(file)
		var record map[string]any
		_ = json.Unmarshal(data, &record)
		record["phase"] = "finished"
		encoded, _ := json.Marshal(record)
		_ = os.WriteFile(file, encoded, 0o600)
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "unknown report phase finished") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("missing dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "absent")
		if _, err := retry.ReadRetryPlan(dir, 1, "failure", nil); err == nil || !strings.Contains(err.Error(), "Reports directory does not exist") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestRetryDelayKeepsLargeSafeIntegers(t *testing.T) {
	const large = int64(4294967296)
	t.Run("policy field", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{retryAfter: large})
		plan := readPlan(t, dir, 1, "failure")
		if len(plan.Items) != 1 || plan.Items[0].RetryAfterSeconds == nil || int64(*plan.Items[0].RetryAfterSeconds) != large {
			t.Errorf("plan = %+v", plan)
		}
		if plan.DelaySeconds != retry.RetryDelayCapSeconds {
			t.Errorf("delay = %d, want %d", plan.DelaySeconds, retry.RetryDelayCapSeconds)
		}
	})
	t.Run("evidence field", func(t *testing.T) {
		dir := t.TempDir()
		writeRecord(t, dir, "run-report-vscode", overrides{evidence: map[string]string{"retry_after_seconds": "4294967296"}})
		plan := readPlan(t, dir, 1, "failure")
		if len(plan.Items) != 1 || plan.Items[0].RetryAfterSeconds == nil || int64(*plan.Items[0].RetryAfterSeconds) != large {
			t.Errorf("plan = %+v", plan)
		}
	})
}

func TestPlanRetryValidation(t *testing.T) {
	if _, err := retry.PlanRetry(nil, 0, "failure", nil); err == nil || !strings.Contains(err.Error(), "Attempt must be a positive integer") {
		t.Errorf("attempt error = %v", err)
	}
	if _, err := retry.PlanRetry(nil, 1, "cancelled", nil); err == nil || !strings.Contains(err.Error(), "Unknown run conclusion") {
		t.Errorf("conclusion error = %v", err)
	}
	bad := int64(0)
	if _, err := retry.PlanRetry(nil, 1, "failure", &bad); err == nil || !strings.Contains(err.Error(), "Max attempts must be a positive integer") {
		t.Errorf("max attempts error = %v", err)
	}
}
