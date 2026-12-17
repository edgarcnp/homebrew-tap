package ci

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
)

// ReportOptions is the report job's state and output paths.
type ReportOptions struct {
	DetectedApp       string
	RequestedApp      string
	RunID             int64
	RunAttempt        int64
	DetectResult      string
	BuildResult       string
	PublishResult     string
	PinCaskResult     string
	Skipped           bool
	RepairCask        bool
	NotReady          bool
	Reason            string
	ResolvedVersion   string
	CaskVersion       string
	RequestID         string
	FragmentsDir      string
	DownloadOutcome   string
	DetectFailureCode string
	Output            string
	PublicOutput      string
}

// ReportResult is the written record and the diagnostics for the run log.
type ReportResult struct {
	Record        report.RunReport
	Written       string
	PublicWritten string
	Landed        []string
	Warnings      []string
}

type failureFragmentDoc struct {
	Code     string         `json:"code"`
	Message  string         `json:"message"`
	Stage    string         `json:"stage"`
	Evidence map[string]any `json:"evidence"`
}

// FindFragments returns every report-code.json below dir, sorted by path.
func FindFragments(dir string) []string {
	if dir == "" {
		return nil
	}
	found := []string{}
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type().IsRegular() && entry.Name() == "report-code.json" {
			found = append(found, path)
		}
		return nil
	})
	sort.Strings(found)
	return found
}

func fragmentString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func readFirstFragment(path string) failureFragmentDoc {
	if path == "" {
		return failureFragmentDoc{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return failureFragmentDoc{}
	}
	var doc failureFragmentDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return failureFragmentDoc{}
	}
	return doc
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	copied := value
	return &copied
}

// WriteRunReport selects the failure fragment, derives the record state and
// writes both the full and redacted records.
func WriteRunReport(opts ReportOptions) (ReportResult, error) {
	if opts.Output == "" {
		return ReportResult{}, fmt.Errorf("report output path is empty")
	}
	result := ReportResult{}
	result.Landed = FindFragments(opts.FragmentsDir)
	result.Warnings = append(result.Warnings, fmt.Sprintf("failure-code download outcome: %s; files found: %d", opts.DownloadOutcome, len(result.Landed)))
	if opts.DetectFailureCode == "success" && len(result.Landed) == 0 {
		result.Warnings = append(result.Warnings, "::error::the detect job uploaded a failure code, but none arrived: this record falls back to its stage heuristic")
	}
	if opts.BuildResult == "failure" && len(result.Landed) == 0 {
		result.Warnings = append(result.Warnings, "::error::the build job failed, but no failure code arrived: this record falls back to its stage heuristic")
	}

	fragment := failureFragmentDoc{}
	if len(result.Landed) > 0 {
		fragment = readFirstFragment(result.Landed[0])
	}
	evidence := map[string]string{}
	for key, value := range fragment.Evidence {
		evidence[key] = fragmentString(value)
	}

	jobStage := ""
	jobResult := ""
	for _, pair := range []struct {
		stage  string
		result string
	}{
		{"detect", opts.DetectResult},
		{"build", opts.BuildResult},
		{"publish", opts.PublishResult},
		{"pin-cask", opts.PinCaskResult},
	} {
		if pair.result == "failure" || pair.result == "cancelled" {
			jobStage = pair.stage
			jobResult = pair.result
			break
		}
	}
	app := opts.DetectedApp
	if app == "" {
		app = opts.RequestedApp
	}

	phase := ""
	stage := ""
	code := ""
	message := ""
	skipReason := ""
	if jobStage != "" {
		phase = "failed"
		stage = fragment.Stage
		if stage == "" {
			stage = jobStage
		}
		if fragment.Code != "" {
			code = fragment.Code
			message = fragment.Message
			if message == "" {
				message = fmt.Sprintf("%s job %s; see the run log", jobStage, jobResult)
			}
		} else {
			switch jobStage {
			case "publish":
				code = "PUBLISH_FAILED"
			case "pin-cask":
				code = "PIN_CASK_FAILED"
			default:
				code = "UNCLASSIFIED"
			}
			message = fmt.Sprintf("%s job %s; see the run log", jobStage, jobResult)
		}
	} else if opts.Skipped {
		phase = "skipped"
		stage = "detect"
		message = opts.Reason
		if message == "" {
			message = "already at upstream"
		}
		if opts.NotReady {
			skipReason = "not-ready"
		}
	} else if opts.RepairCask {
		phase = "succeeded"
		stage = "pin-cask"
		message = opts.Reason
		if message == "" {
			message = "cask pin caught up to the published release"
		}
	} else {
		phase = "succeeded"
		stage = "publish"
		message = opts.Reason
		if message == "" {
			message = "run completed"
		}
	}

	input := report.ReportInput{
		App:             app,
		RunID:           opts.RunID,
		RunAttempt:      opts.RunAttempt,
		Phase:           phase,
		Stage:           stage,
		Message:         message,
		RequestID:       optionalString(opts.RequestID),
		ResolvedVersion: optionalString(opts.ResolvedVersion),
		CaskVersion:     optionalString(opts.CaskVersion),
	}
	if code != "" {
		input.Code = report.FailureCode(code)
		if len(evidence) > 0 {
			input.Evidence = evidence
		}
	}
	if skipReason != "" {
		input.Reason = skipReason
	}
	record, err := report.BuildReport(input)
	if err != nil {
		return ReportResult{}, err
	}
	written, err := report.WriteReport(opts.Output, record)
	if err != nil {
		return ReportResult{}, err
	}
	result.Record = record
	result.Written = written
	if opts.PublicOutput != "" {
		publicPath, err := report.WritePublicReport(opts.PublicOutput, record)
		if err != nil {
			return ReportResult{}, err
		}
		result.PublicWritten = publicPath
	}
	return result, nil
}

// FormatWarningLine joins warnings for tests and logs.
func FormatWarningLine(warnings []string) string {
	return strings.Join(warnings, "\n")
}
