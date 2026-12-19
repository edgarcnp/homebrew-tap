package report_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

const eventID = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"

var uuidPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func strPtr(s string) *string { return &s }

func baseInput() report.ReportInput {
	return report.ReportInput{
		App:        "vscode",
		RunID:      42,
		RunAttempt: 2,
		Phase:      "failed",
		Stage:      "detect",
		Message:    "boom",
		EventID:    strPtr(eventID),
	}
}

func TestBuildReportCopiesEveryFailureVerdict(t *testing.T) {
	for code, spec := range report.FailureCodes {
		input := baseInput()
		input.Code = code
		got, err := report.BuildReport(input)
		if err != nil {
			t.Fatalf("BuildReport(%s): %v", code, err)
		}
		if got.Code != code || got.Class != spec.Class || got.Retryable == nil || *got.Retryable != spec.Retryable {
			t.Errorf("%s: got code=%q class=%q retryable=%v; want class=%q retryable=%v", code, got.Code, got.Class, got.Retryable, spec.Class, spec.Retryable)
		}
		if spec.RetryAfterSeconds != nil {
			value, ok := got.RetryAfterSeconds.(int)
			if !ok || value != *spec.RetryAfterSeconds {
				t.Errorf("%s: retry_after = %v, want %d", code, got.RetryAfterSeconds, *spec.RetryAfterSeconds)
			}
		} else if got.RetryAfterSeconds != nil {
			if ptr, ok := got.RetryAfterSeconds.(*int); !ok || ptr != nil {
				t.Errorf("%s: retry_after = %v, want null", code, got.RetryAfterSeconds)
			}
		}
	}
}

func TestBuildReportNonFailureCarriesNoVerdict(t *testing.T) {
	input := baseInput()
	input.Phase = "skipped"
	input.Stage = "detect"
	input.Code = ""
	input.Reason = "not-ready"
	input.Message = "not-ready: upstream publishes 1.0.0; requested 1.1.0"
	input.ResolvedVersion = strPtr("1.0.0")
	got, err := report.BuildReport(input)
	if err != nil {
		t.Fatal(err)
	}
	if got.Code != "" || got.Class != "" || got.Retryable != nil || got.RetryAfterSeconds != nil {
		t.Errorf("non-failure verdict leaked: %+v", got)
	}
	if got.Reason != "not-ready" || got.ResolvedVersion == nil || *got.ResolvedVersion != "1.0.0" {
		t.Errorf("skip fields wrong: %+v", got)
	}
}

func TestBuildReportRejectsBadReason(t *testing.T) {
	input := baseInput()
	input.Code = "BUILD_FAILED"
	input.Reason = "not-ready"
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "carries no reason") {
		t.Errorf("reason on failed error = %v", err)
	}
	input = baseInput()
	input.Phase = "skipped"
	input.Reason = "unknown"
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "Unknown report reason") {
		t.Errorf("unknown reason error = %v", err)
	}
}

func TestBuildReportMintsAndValidatesEventID(t *testing.T) {
	input := baseInput()
	input.Phase = "succeeded"
	input.Code = ""
	input.EventID = nil
	got, err := report.BuildReport(input)
	if err != nil {
		t.Fatal(err)
	}
	if !uuidPattern.MatchString(got.EventID) || got.EventID != strings.ToLower(got.EventID) {
		t.Errorf("minted event id = %q", got.EventID)
	}
	for _, bad := range []string{"42:1:vscode", "", "3f2504e0-4f89-41d3-9a0c-0305e82c330", "NOT-A-UUID"} {
		input := baseInput()
		input.Phase = "succeeded"
		input.Code = ""
		input.EventID = strPtr(bad)
		if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "Invalid report event id") {
			t.Errorf("event id %q error = %v", bad, err)
		}
	}
}

func TestBuildReportRequestID(t *testing.T) {
	input := baseInput()
	input.Phase = "succeeded"
	input.Code = ""
	input.RequestID = nil
	got, err := report.BuildReport(input)
	if err != nil || got.RequestID != nil {
		t.Fatalf("nil request id = %+v, %v", got, err)
	}
	req := "req-01J0Z6B8Y4"
	input.RequestID = &req
	got, err = report.BuildReport(input)
	if err != nil || got.RequestID == nil || *got.RequestID != req {
		t.Fatalf("request id = %+v, %v", got, err)
	}
	redacted := report.RedactReport(got)
	if redacted.RequestID != nil {
		t.Errorf("redacted request id = %v", *redacted.RequestID)
	}
	bad := "req secret"
	input.RequestID = &bad
	_, err = report.BuildReport(input)
	if err == nil || !strings.Contains(err.Error(), "Invalid report request id") || strings.Contains(err.Error(), bad) {
		t.Errorf("bad request id error = %v", err)
	}
	newline := "two\nlines"
	input.RequestID = &newline
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "newlines or NUL") {
		t.Errorf("newline request id error = %v", err)
	}
	long := "x" + strings.Repeat("y", 128)
	input.RequestID = &long
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "longer than 128") {
		t.Errorf("long request id error = %v", err)
	}
}

func TestBuildReportEvidence(t *testing.T) {
	input := baseInput()
	input.Code = "UPSTREAM_UNAVAILABLE"
	input.Evidence = map[string]string{"http_status": "503"}
	got, err := report.BuildReport(input)
	if err != nil || got.Evidence["http_status"] != "503" {
		t.Fatalf("evidence = %+v, %v", got.Evidence, err)
	}
	input.Evidence = map[string]string{"not-snake": "x"}
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "key is not snake_case") {
		t.Errorf("bad key error = %v", err)
	}
	input.Evidence = map[string]string{"reason": strings.Repeat("x", 5*1024)}
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "caps an evidence value at 256") {
		t.Errorf("long value error = %v", err)
	}
	input.Evidence = map[string]string{"reason": strings.Repeat("é", 129)}
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "caps an evidence value at 256") {
		t.Errorf("multi-byte value error = %v", err)
	}
	wide := map[string]string{}
	for i := 0; i < 20; i++ {
		wide["detail_"+itoa(i)] = strings.Repeat("x", 250)
	}
	input.Evidence = wide
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "caps it at 4096") {
		t.Errorf("wide evidence error = %v", err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestBuildReportMessageClampAndVersionCap(t *testing.T) {
	input := baseInput()
	input.Code = "BUILD_FAILED"
	input.Message = strings.Repeat("x", 2048)
	got, err := report.BuildReport(input)
	if err != nil || got.Message != input.Message {
		t.Fatalf("at-bound message changed: len=%d err=%v", len(got.Message), err)
	}
	input.Message = strings.Repeat("x", 2049)
	got, err = report.BuildReport(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Message) > 2048 || !strings.HasPrefix(got.Message, "xxx") || !strings.HasSuffix(got.Message, "... [truncated]") {
		t.Errorf("ascii clamp = %q", got.Message)
	}
	input.Message = strings.Repeat("é", 1025)
	got, err = report.BuildReport(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Message) > 2048 || !strings.HasSuffix(got.Message, "... [truncated]") || strings.ContainsRune(got.Message, '\uFFFD') {
		t.Errorf("wide clamp invalid: bytes=%d", len(got.Message))
	}
	input.Message = "boom"
	input.ResolvedVersion = strPtr(strings.Repeat("v", 257))
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "caps it at 256") {
		t.Errorf("version cap error = %v", err)
	}
	input.ResolvedVersion = nil
	input.Message = ""
	if _, err := report.BuildReport(input); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Errorf("empty message error = %v", err)
	}
}

func TestGoldenRunReports(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "contract")
	finished, err := time.Parse(time.RFC3339Nano, "2026-12-17T16:21:19.656Z")
	if err != nil {
		t.Fatal(err)
	}
	got, err := report.BuildReport(report.ReportInput{
		App:             "zed",
		RunID:           42,
		RunAttempt:      2,
		Phase:           "failed",
		Stage:           "build",
		Code:            "BUILD_FAILED",
		Message:         "build failed",
		RequestID:       strPtr("req-123"),
		EventID:         strPtr(eventID),
		ResolvedVersion: strPtr("1.33.0"),
		CaskVersion:     strPtr("1.32.0"),
		Evidence:        map[string]string{"reason": "test"},
		FinishedAt:      finished,
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "report.json")
	if _, err := report.WriteReport(out, got); err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(dir, "report-public.json")
	if _, err := report.WritePublicReport(pub, got); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, fixture string }{{out, "run-report.json"}, {pub, "run-report-public.json"}} {
		want, err := os.ReadFile(filepath.Join(root, tc.fixture))
		if err != nil {
			t.Fatal(err)
		}
		have, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(have, want) {
			t.Errorf("%s mismatch:\n got: %s\nwant: %s", tc.fixture, have, want)
		}
	}
	info, err := os.Stat(out)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("report mode = %v, %v", info.Mode().Perm(), err)
	}
}

func TestFailureFragmentGoldenAndFlattening(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "contract")
	dir := t.TempDir()
	out := filepath.Join(dir, "fragment.json")
	if _, err := report.WriteFailureFragment(out, report.FailureFragment{
		Code:    "DESCRIPTOR_INVALID",
		Message: "Unknown app \"no-such-app\" (no packaging/apps or packaging/fonts entry)",
	}); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(root, "failure-fragment.json"))
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, want) {
		t.Errorf("fragment mismatch:\n got: %s\nwant: %s", have, want)
	}
	flattened := filepath.Join(dir, "flattened.json")
	if _, err := report.WriteFailureFragment(flattened, report.FailureFragment{
		Code:     "UNCLASSIFIED",
		Message:  "line one\r\n\n\x00line two",
		Stage:    "build",
		Evidence: map[string]string{"reason": "test"},
	}); err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	data, err := os.ReadFile(flattened)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["message"] != "line one line two" {
		t.Errorf("flattened message = %q", parsed["message"])
	}
	if parsed["stage"] != "build" {
		t.Errorf("stage = %v", parsed["stage"])
	}
	if !bytes.HasSuffix(data, []byte("\n")) || bytes.Contains(data, []byte("  ")) {
		t.Errorf("fragment not compact: %q", data)
	}
	if _, err := report.WriteFailureFragment(flattened, report.FailureFragment{
		Code:    "UNCLASSIFIED",
		Message: "x",
		Stage:   "bogus",
	}); err == nil || !strings.Contains(err.Error(), "Unknown fragment stage") {
		t.Errorf("bad stage error = %v", err)
	}
	if _, err := report.WriteFailureFragment(flattened, report.FailureFragment{
		Code:    "UNCLASSIFIED",
		Message: "",
	}); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Errorf("empty message error = %v", err)
	}
	if _, err := report.WriteFailureFragment(flattened, report.FailureFragment{
		Code:    "NOT_A_CODE",
		Message: "x",
	}); err == nil || !strings.Contains(err.Error(), "Unknown failure code") {
		t.Errorf("bad code error = %v", err)
	}
	bigEvidence := map[string]string{}
	for index := 0; index < 20; index++ {
		bigEvidence[fmt.Sprintf("key_%d", index)] = strings.Repeat("a", 256)
	}
	if _, err := report.WriteFailureFragment(flattened, report.FailureFragment{
		Code:     "UNCLASSIFIED",
		Message:  "x",
		Evidence: bigEvidence,
	}); err == nil || !strings.Contains(err.Error(), "caps it at 4096") {
		t.Errorf("oversized evidence error = %v", err)
	}
}
