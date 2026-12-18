package retry

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

// Initial run plus one automatic re-run.
const MaxAttempts int64 = 2

// RetryDelayCapSeconds bounds the one waiting job.
const RetryDelayCapSeconds = 300

// ReportFileName is the public artifact `tapbuild report` writes.
const ReportFileName = "run-report-public.json"

// RetryConclusions are the conclusions the workflow forwards.
var RetryConclusions = []string{"failure", "timed_out"}

var digitsOnly = regexp.MustCompile("^[0-9]+$")

// RetryItem is one actionable record.
type RetryItem struct {
	App               string  `json:"app"`
	Code              string  `json:"code"`
	Class             string  `json:"class"`
	Stage             string  `json:"stage"`
	Message           string  `json:"message"`
	Retryable         bool    `json:"retryable"`
	ResolvedVersion   *string `json:"resolved_version"`
	CaskVersion       *string `json:"cask_version"`
	RetryAfterSeconds *int64  `json:"retry_after_seconds"`
}

// RetryPlan is the serialized decision the workflow reads.
type RetryPlan struct {
	Retry        bool        `json:"retry"`
	Action       *string     `json:"action"`
	Reason       string      `json:"reason"`
	DelaySeconds int64       `json:"delay_seconds"`
	Attempt      int64       `json:"attempt"`
	MaxAttempts  int64       `json:"max_attempts"`
	Items        []RetryItem `json:"items"`
}

func result(items []RetryItem, attempt, maxAttempts int64, retry bool, reason string, action *string, delaySeconds int64) RetryPlan {
	if items == nil {
		items = []RetryItem{}
	}
	return RetryPlan{
		Retry:        retry,
		Action:       action,
		Reason:       reason,
		DelaySeconds: delaySeconds,
		Attempt:      attempt,
		MaxAttempts:  maxAttempts,
		Items:        items,
	}
}

// PlanRetry applies the retry decision table.
func PlanRetry(items []RetryItem, attempt int64, conclusion string, maxAttempts *int64) (RetryPlan, error) {
	limit := MaxAttempts
	if maxAttempts != nil {
		limit = *maxAttempts
	}
	if attempt <= 0 {
		return RetryPlan{}, fmt.Errorf("Attempt must be a positive integer, got %d", attempt)
	}
	if limit <= 0 {
		return RetryPlan{}, fmt.Errorf("Max attempts must be a positive integer, got %d", limit)
	}
	if !slices.Contains(RetryConclusions, conclusion) {
		return RetryPlan{}, fmt.Errorf("Unknown run conclusion: %s", conclusion)
	}
	if len(items) == 0 {
		if attempt < limit {
			action := "rerun-failed-jobs"
			if conclusion == "timed_out" {
				action = "rerun"
			}
			return result(items, attempt, limit, true, "infra", &action, 0), nil
		}
		return result(items, attempt, limit, false, "budget", nil, 0), nil
	}
	for _, item := range items {
		if !item.Retryable {
			return result(items, attempt, limit, false, "terminal", nil, 0), nil
		}
	}
	if attempt >= limit {
		return result(items, attempt, limit, false, "budget", nil, 0), nil
	}
	action := "rerun-failed-jobs"
	if conclusion == "timed_out" {
		action = "rerun"
	}
	delay := int64(0)
	if conclusion != "timed_out" {
		maxDelay := int64(0)
		for _, item := range items {
			if item.RetryAfterSeconds != nil && *item.RetryAfterSeconds > maxDelay {
				maxDelay = *item.RetryAfterSeconds
			}
		}
		delay = maxDelay
		if delay > RetryDelayCapSeconds {
			delay = RetryDelayCapSeconds
		}
	}
	return result(items, attempt, limit, true, "retryable", &action, delay), nil
}

func numberToInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseInt(v.String(), 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, jscompat.IsSafeInteger(parsed)
	case float64:
		if math.Trunc(v) != v || v > float64(jscompat.MaxSafeInteger) || v < -float64(jscompat.MaxSafeInteger) {
			return 0, false
		}
		return int64(v), true
	case int64:
		return v, jscompat.IsSafeInteger(v)
	default:
		return 0, false
	}
}

func stringField(record map[string]any, key, file string) (string, error) {
	value, ok := record[key]
	if !ok {
		return "", fmt.Errorf("%s: %s must be a non-empty string", file, key)
	}
	text, ok := value.(string)
	if !ok || text == "" {
		return "", fmt.Errorf("%s: %s must be a non-empty string", file, key)
	}
	if _, err := guard.SingleLine(text, file+": "+key); err != nil {
		return "", err
	}
	if len(text) > report.StringMaxBytes {
		return "", fmt.Errorf("%s: %s is %d bytes; the report caps it at %d", file, key, len(text), report.StringMaxBytes)
	}
	return text, nil
}

func integerField(record map[string]any, key, file string) (int64, error) {
	value, ok := record[key]
	if !ok {
		return 0, fmt.Errorf("%s: %s must be a positive integer", file, key)
	}
	parsed, ok := numberToInt64(value)
	if !ok || parsed <= 0 {
		return 0, fmt.Errorf("%s: %s must be a positive integer", file, key)
	}
	return parsed, nil
}

func optionalVersion(record map[string]any, key, file string) (*string, error) {
	value, present := record[key]
	if !present || value == nil {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("%s: %s must be a string or null", file, key)
	}
	if _, err := guard.SingleLine(text, file+": "+key); err != nil {
		return nil, err
	}
	if len(text) > report.StringMaxBytes {
		return nil, fmt.Errorf("%s: %s is %d bytes; the report caps it at %d", file, key, len(text), report.StringMaxBytes)
	}
	return &text, nil
}

func retryDelay(record map[string]any, file string) (*int64, error) {
	var delay *int64
	if policy, present := record["retry_after_seconds"]; present && policy != nil {
		parsed, ok := numberToInt64(policy)
		if !ok || parsed < 0 {
			return nil, fmt.Errorf("%s: retry_after_seconds must be a non-negative integer or null", file)
		}
		value := parsed
		delay = &value
	}
	if evidence, ok := record["evidence"].(map[string]any); ok {
		if raw, ok := evidence["retry_after_seconds"].(string); ok && digitsOnly.MatchString(raw) {
			if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && jscompat.IsSafeInteger(seconds) {
				current := int64(0)
				if delay != nil {
					current = *delay
				}
				if seconds > current {
					value := seconds
					delay = &value
				}
			}
		}
	}
	return delay, nil
}

type parsedRecord struct {
	attempt int64
	failed  bool
	item    RetryItem
}

func readRecord(file string) (*parsedRecord, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %v", file, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("%s is not valid JSON: unexpected trailing data", file)
		}
		return nil, fmt.Errorf("%s is not valid JSON: %v", file, err)
	}
	record, ok := guard.IsRecord(parsed)
	if !ok {
		return nil, fmt.Errorf("%s is not a JSON object", file)
	}
	phase, err := stringField(record, "phase", file)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(report.ReportPhases, phase) {
		return nil, fmt.Errorf("%s: unknown report phase %s", file, phase)
	}
	appText, err := stringField(record, "app", file)
	if err != nil {
		return nil, err
	}
	if err := guard.Matches(appText, guard.AppID, file+": app"); err != nil {
		return nil, err
	}
	attempt, err := integerField(record, "run_attempt", file)
	if err != nil {
		return nil, err
	}
	stage, err := stringField(record, "stage", file)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(report.ReportStages, stage) {
		return nil, fmt.Errorf("%s: unknown report stage %s", file, stage)
	}
	message, err := stringField(record, "message", file)
	if err != nil {
		return nil, err
	}
	if len(message) > report.MessageMaxBytes {
		return nil, fmt.Errorf("%s: message is %d bytes; the report caps it at %d", file, len(message), report.MessageMaxBytes)
	}
	resolvedVersion, err := optionalVersion(record, "resolved_version", file)
	if err != nil {
		return nil, err
	}
	caskVersion, err := optionalVersion(record, "cask_version", file)
	if err != nil {
		return nil, err
	}
	entry := &parsedRecord{
		attempt: attempt,
		item: RetryItem{
			App:             appText,
			Stage:           stage,
			Message:         message,
			ResolvedVersion: resolvedVersion,
			CaskVersion:     caskVersion,
		},
	}
	if phase != "failed" {
		return entry, nil
	}
	rawRetryable, present := record["retryable"]
	retryable, ok := rawRetryable.(bool)
	if !present || !ok {
		return nil, fmt.Errorf("%s: a failed record needs a boolean retryable", file)
	}
	code, err := stringField(record, "code", file)
	if err != nil {
		return nil, err
	}
	class, err := stringField(record, "class", file)
	if err != nil {
		return nil, err
	}
	delay, err := retryDelay(record, file)
	if err != nil {
		return nil, err
	}
	entry.failed = true
	entry.item.Code = code
	entry.item.Class = class
	entry.item.Retryable = retryable
	entry.item.RetryAfterSeconds = delay
	return entry, nil
}

func reportFiles(reportsDir string) ([]string, error) {
	info, err := os.Stat(reportsDir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("Reports directory does not exist: %s", reportsDir)
	}
	var files []string
	err = filepath.WalkDir(reportsDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && entry.Name() == ReportFileName {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	return files, nil
}

func readItems(reportsDir string) ([]RetryItem, error) {
	files, err := reportFiles(reportsDir)
	if err != nil {
		return nil, err
	}
	byApp := map[string]parsedRecord{}
	for _, file := range files {
		record, err := readRecord(file)
		if err != nil {
			return nil, err
		}
		previous, exists := byApp[record.item.App]
		if !exists || record.attempt >= previous.attempt {
			byApp[record.item.App] = *record
		}
	}
	items := make([]RetryItem, 0, len(byApp))
	for _, record := range byApp {
		if record.failed {
			items = append(items, record.item)
		}
	}
	slices.SortFunc(items, func(a, b RetryItem) int { return cmp.Compare(a.App, b.App) })
	return items, nil
}

// ReadRetryPlan reads a run's report directory and returns the plan.
func ReadRetryPlan(reportsDir string, attempt int64, conclusion string, maxAttempts *int64) (RetryPlan, error) {
	items, err := readItems(reportsDir)
	if err != nil {
		return RetryPlan{}, err
	}
	return PlanRetry(items, attempt, conclusion, maxAttempts)
}
