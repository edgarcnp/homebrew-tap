package report

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

// The API's phases.
var ReportPhases = []string{"accepted", "succeeded", "failed", "skipped"}

// Typed reasons a skipped report can carry.
var ReportSkipReasons = []string{"not-ready"}

// The stages a report or fragment can name.
var ReportStages = []string{"plan", "detect", "toolchain", "build", "publish", "pin-cask"}

// FailureClass is the failure taxonomy the retry plan acts on.
type FailureClass string

const (
	ClassTransient FailureClass = "transient"
	ClassPermanent FailureClass = "permanent"
	ClassConfig    FailureClass = "config"
	ClassInfra     FailureClass = "infra"
)

// FailureCode names a classified failure site.
type FailureCode string

// FailureCodeSpec is the verdict copied onto a failed record.
type FailureCodeSpec struct {
	Class             FailureClass
	Retryable         bool
	RetryAfterSeconds *int
}

func intPtr(value int) *int { return &value }

// FailureCodes is the classification contract.
var FailureCodes = map[FailureCode]FailureCodeSpec{
	"UPSTREAM_UNAVAILABLE": {Class: ClassTransient, Retryable: true},
	"UPSTREAM_CONFLICT":    {Class: ClassTransient, Retryable: true, RetryAfterSeconds: intPtr(60)},
	"TOOLCHAIN_DOWNLOAD":   {Class: ClassTransient, Retryable: true},
	"PUBLISH_FAILED":       {Class: ClassTransient, Retryable: true},
	"PIN_CASK_FAILED":      {Class: ClassTransient, Retryable: true},
	"UNCLASSIFIED":         {Class: ClassInfra, Retryable: true, RetryAfterSeconds: intPtr(300)},
	"BUILD_FAILED":         {Class: ClassPermanent, Retryable: false},
	"MISSING_PAYLOAD_LIB":  {Class: ClassPermanent, Retryable: false},
	"SMOKE_FAILED":         {Class: ClassPermanent, Retryable: false},
	"UPDATER_RESIDUAL":     {Class: ClassPermanent, Retryable: false},
	"ARTIFACT_MISSING":     {Class: ClassPermanent, Retryable: false},
	"GUARD_VIOLATION":      {Class: ClassPermanent, Retryable: false},
	"CHECKSUM_MISMATCH":    {Class: ClassPermanent, Retryable: false},
	"USAGE":                {Class: ClassConfig, Retryable: false},
	"DESCRIPTOR_INVALID":   {Class: ClassConfig, Retryable: false},
	"UNKNOWN_APP":          {Class: ClassConfig, Retryable: false},
}

// FailureCodeOrder pins the order failure codes are listed in.
var FailureCodeOrder = []FailureCode{
	"UPSTREAM_UNAVAILABLE",
	"UPSTREAM_CONFLICT",
	"TOOLCHAIN_DOWNLOAD",
	"PUBLISH_FAILED",
	"PIN_CASK_FAILED",
	"UNCLASSIFIED",
	"BUILD_FAILED",
	"MISSING_PAYLOAD_LIB",
	"SMOKE_FAILED",
	"UPDATER_RESIDUAL",
	"ARTIFACT_MISSING",
	"GUARD_VIOLATION",
	"CHECKSUM_MISMATCH",
	"USAGE",
	"DESCRIPTOR_INVALID",
	"UNKNOWN_APP",
}

const (
	MessageMaxBytes       = 2048
	StringMaxBytes        = 256
	BodyMaxBytes          = 64 * 1024
	EvidenceValueMaxBytes = 256
	EvidenceMaxBytes      = 4096
	correlationIDMaxLen   = 128
	messageTruncationMark = "... [truncated]"
)

var (
	correlationIDPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]*$")
	uuidPattern          = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	evidenceKeyPattern   = regexp.MustCompile("^[a-z][a-z0-9_]*$")
	fragmentFlatten      = regexp.MustCompile("[\r\n\x00]+")
)

// EvidenceKeyPattern is exported for the CLI and other emitters.
var EvidenceKeyPattern = evidenceKeyPattern

// ReportInput is the caller's request to build a record.
type ReportInput struct {
	App             string
	RunID           int64
	RunAttempt      int64
	Phase           string
	Stage           string
	Code            FailureCode
	Reason          string
	Message         string
	RequestID       *string
	EventID         *string
	ResolvedVersion *string
	CaskVersion     *string
	Evidence        map[string]string
	FinishedAt      time.Time
}

// RunReport is the serialized record. Field order is the wire order.
type RunReport struct {
	EventID           string            `json:"event_id"`
	RequestID         *string           `json:"request_id"`
	App               string            `json:"app"`
	Phase             string            `json:"phase"`
	RunID             int64             `json:"run_id"`
	RunAttempt        int64             `json:"run_attempt"`
	Stage             string            `json:"stage"`
	Message           string            `json:"message"`
	ResolvedVersion   *string           `json:"resolved_version"`
	CaskVersion       *string           `json:"cask_version"`
	FinishedAt        string            `json:"finished_at"`
	Reason            string            `json:"reason,omitempty"`
	Code              FailureCode       `json:"code,omitempty"`
	Class             FailureClass      `json:"class,omitempty"`
	Retryable         *bool             `json:"retryable,omitempty"`
	RetryAfterSeconds any               `json:"retry_after_seconds,omitempty"`
	Evidence          map[string]string `json:"evidence,omitempty"`
}

func containsString(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func utf16Length(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func truncateToBytes(value string, max int) string {
	used := 0
	end := 0
	for index := 0; index < len(value); {
		_, size := utf8.DecodeRuneInString(value[index:])
		if used+size > max {
			break
		}
		used += size
		index += size
		end = index
	}
	return value[:end]
}

func clampMessage(value string) string {
	if len(value) <= MessageMaxBytes {
		return value
	}
	budget := MessageMaxBytes - len(messageTruncationMark)
	return truncateToBytes(value, budget) + messageTruncationMark
}

func assertCorrelationID(value, label string, echo bool) (string, error) {
	if _, err := guard.SingleLine(value, label); err != nil {
		return "", err
	}
	if utf16Length(value) > correlationIDMaxLen {
		return "", fmt.Errorf("%s is longer than %d characters", label, correlationIDMaxLen)
	}
	if !correlationIDPattern.MatchString(value) {
		if echo {
			return "", fmt.Errorf("Invalid %s: %s", label, value)
		}
		return "", fmt.Errorf("Invalid %s", label)
	}
	return value, nil
}

func assertUUID(value, label string) (string, error) {
	if _, err := guard.SingleLine(value, label); err != nil {
		return "", err
	}
	if !uuidPattern.MatchString(value) {
		return "", fmt.Errorf("Invalid %s: %s", label, value)
	}
	return value, nil
}

func assertByteLength(value string, max int, label string) (string, error) {
	if len(value) > max {
		return "", fmt.Errorf("%s is %d bytes; the API caps it at %d", label, len(value), max)
	}
	return value, nil
}

func optionalString(value *string, label string) (*string, error) {
	if value == nil || *value == "" {
		return nil, nil
	}
	if _, err := guard.SingleLine(*value, label); err != nil {
		return nil, err
	}
	if _, err := assertByteLength(*value, StringMaxBytes, label); err != nil {
		return nil, err
	}
	copied := *value
	return &copied, nil
}

func mintUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32], nil
}

// AssertEvidenceValue validates one evidence value at the site that produced it.
func AssertEvidenceValue(value, label string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", fmt.Errorf("%s must be a single line", label)
	}
	if len(value) > EvidenceValueMaxBytes {
		return "", fmt.Errorf("%s is %d bytes; the API caps an evidence value at %d", label, len(value), EvidenceValueMaxBytes)
	}
	return value, nil
}

func validateEvidence(evidence map[string]string, keyLabel, valueLabel string) error {
	keys := make([]string, 0, len(evidence))
	for key := range evidence {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !evidenceKeyPattern.MatchString(key) {
			return fmt.Errorf("%s is not snake_case: %s", keyLabel, key)
		}
		if _, err := AssertEvidenceValue(evidence[key], fmt.Sprintf("%s for %s", valueLabel, key)); err != nil {
			return err
		}
	}
	return nil
}

// BuildReport validates the input and produces the record.
func BuildReport(input ReportInput) (RunReport, error) {
	if err := guard.Matches(input.App, guard.AppID, "report app"); err != nil {
		return RunReport{}, err
	}
	rawMessage, err := guard.SingleLine(input.Message, "report message")
	if err != nil {
		return RunReport{}, err
	}
	message := clampMessage(rawMessage)
	if message == "" {
		return RunReport{}, fmt.Errorf("Report message must not be empty")
	}
	if input.RunID <= 0 {
		return RunReport{}, fmt.Errorf("Report run id is not a sane run number: %d", input.RunID)
	}
	if input.RunAttempt <= 0 {
		return RunReport{}, fmt.Errorf("Report run attempt is not a sane attempt number: %d", input.RunAttempt)
	}
	if !containsString(ReportStages, input.Stage) {
		return RunReport{}, fmt.Errorf("Unknown report stage: %s", input.Stage)
	}
	if !containsString(ReportPhases, input.Phase) {
		return RunReport{}, fmt.Errorf("Unknown report phase: %s", input.Phase)
	}
	if input.Phase == "failed" && input.Code == "" {
		return RunReport{}, fmt.Errorf("A failed report needs a failure code")
	}
	if input.Phase != "failed" && input.Code != "" {
		return RunReport{}, fmt.Errorf("A %s report carries no failure code", input.Phase)
	}
	if input.Reason != "" {
		if input.Phase != "skipped" {
			return RunReport{}, fmt.Errorf("A %s report carries no reason", input.Phase)
		}
		if !containsString(ReportSkipReasons, input.Reason) {
			return RunReport{}, fmt.Errorf("Unknown report reason: %s", input.Reason)
		}
	}
	var requestID *string
	if input.RequestID != nil {
		checked, err := assertCorrelationID(*input.RequestID, "report request id", false)
		if err != nil {
			return RunReport{}, err
		}
		requestID = &checked
	}
	var eventID string
	if input.EventID == nil {
		eventID, err = mintUUID()
		if err != nil {
			return RunReport{}, err
		}
	} else {
		eventID, err = assertUUID(*input.EventID, "report event id")
		if err != nil {
			return RunReport{}, err
		}
	}
	resolvedVersion, err := optionalString(input.ResolvedVersion, "report resolved version")
	if err != nil {
		return RunReport{}, err
	}
	caskVersion, err := optionalString(input.CaskVersion, "report cask version")
	if err != nil {
		return RunReport{}, err
	}
	finishedAt := input.FinishedAt
	if finishedAt.IsZero() {
		finishedAt = time.Now()
	}
	record := RunReport{
		EventID:         eventID,
		RequestID:       requestID,
		App:             input.App,
		Phase:           input.Phase,
		RunID:           input.RunID,
		RunAttempt:      input.RunAttempt,
		Stage:           input.Stage,
		Message:         message,
		ResolvedVersion: resolvedVersion,
		CaskVersion:     caskVersion,
		FinishedAt:      finishedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	if input.Reason != "" {
		record.Reason = input.Reason
	}
	if input.Code != "" {
		spec, ok := FailureCodes[input.Code]
		if !ok {
			return RunReport{}, fmt.Errorf("Unknown failure code: %s", input.Code)
		}
		record.Code = input.Code
		record.Class = spec.Class
		retryable := spec.Retryable
		record.Retryable = &retryable
		if spec.RetryAfterSeconds != nil {
			record.RetryAfterSeconds = *spec.RetryAfterSeconds
		} else {
			record.RetryAfterSeconds = (*int)(nil)
		}
	}
	if len(input.Evidence) > 0 {
		if err := validateEvidence(input.Evidence, "Report evidence key", "report evidence value"); err != nil {
			return RunReport{}, err
		}
		encoded, err := json.Marshal(input.Evidence)
		if err != nil {
			return RunReport{}, err
		}
		if len(encoded) > EvidenceMaxBytes {
			return RunReport{}, fmt.Errorf("Report evidence is %d bytes serialized; the API caps it at %d", len(encoded), EvidenceMaxBytes)
		}
		record.Evidence = make(map[string]string, len(input.Evidence))
		for key, value := range input.Evidence {
			record.Evidence[key] = value
		}
	}
	body, err := orderedjson.MarshalJSONIndent(record)
	if err != nil {
		return RunReport{}, err
	}
	if len(body) > BodyMaxBytes {
		return RunReport{}, fmt.Errorf("Report body is %d bytes; the API caps it at %d", len(body), BodyMaxBytes)
	}
	return record, nil
}

// WriteReport writes the record atomically and returns the path it wrote.
func WriteReport(outputPath string, record RunReport) (string, error) {
	data, err := orderedjson.MarshalJSONIndent(record)
	if err != nil {
		return "", err
	}
	if err := atomicfile.Write(outputPath, data, 0o600); err != nil {
		return "", err
	}
	return outputPath, nil
}

// RedactReport returns the public copy with the dispatch correlation id nulled.
func RedactReport(record RunReport) RunReport {
	redacted := record
	redacted.RequestID = nil
	return redacted
}

// WritePublicReport writes the redacted public copy atomically.
func WritePublicReport(outputPath string, record RunReport) (string, error) {
	data, err := orderedjson.MarshalJSONIndent(RedactReport(record))
	if err != nil {
		return "", err
	}
	if err := atomicfile.Write(outputPath, data, 0o600); err != nil {
		return "", err
	}
	return outputPath, nil
}

// FailureFragment is what a failure site writes for the report job to merge.
type FailureFragment struct {
	Code     FailureCode       `json:"code"`
	Message  string            `json:"message"`
	Stage    string            `json:"stage,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}

// ValidateFailureFragment checks a fragment against the report contract.
func ValidateFailureFragment(fragment FailureFragment) error {
	if _, ok := FailureCodes[fragment.Code]; !ok {
		return fmt.Errorf("Unknown failure code: %s", fragment.Code)
	}
	if fragment.Stage != "" && !containsString(ReportStages, fragment.Stage) {
		return fmt.Errorf("Unknown fragment stage: %s", fragment.Stage)
	}
	if strings.ContainsAny(fragment.Message, "\r\n\x00") {
		return fmt.Errorf("Fragment message must be a single line")
	}
	if len(fragment.Evidence) > 0 {
		if err := validateEvidence(fragment.Evidence, "Fragment evidence key", "Fragment evidence value"); err != nil {
			return err
		}
		encoded, err := json.Marshal(fragment.Evidence)
		if err != nil {
			return err
		}
		if len(encoded) > EvidenceMaxBytes {
			return fmt.Errorf("Fragment evidence is %d bytes serialized; the API caps it at %d", len(encoded), EvidenceMaxBytes)
		}
	}
	return nil
}

// WriteFailureFragment flattens, clamps and atomically writes a fragment.
func WriteFailureFragment(outputPath string, failure FailureFragment) (string, error) {
	fragment := FailureFragment{
		Code:    failure.Code,
		Message: clampMessage(fragmentFlatten.ReplaceAllString(failure.Message, " ")),
		Stage:   failure.Stage,
	}
	if len(failure.Evidence) > 0 {
		fragment.Evidence = make(map[string]string, len(failure.Evidence))
		for key, value := range failure.Evidence {
			fragment.Evidence[key] = value
		}
	}
	if err := ValidateFailureFragment(fragment); err != nil {
		return "", err
	}
	data, err := orderedjson.MarshalJSONCompact(fragment)
	if err != nil {
		return "", err
	}
	data = append(data, '\n')
	if err := atomicfile.Write(outputPath, data, 0o600); err != nil {
		return "", err
	}
	return outputPath, nil
}
