package ci

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/gate"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

func testRepo(t *testing.T) repo.Repo {
	t.Helper()
	return repo.Repo{Root: testutil.RepoRoot(t)}
}

func TestPlanApps(t *testing.T) {
	repo := testRepo(t)
	all, err := PlanApps(repo, "all")
	if err != nil || !all.All || len(all.Apps) == 0 {
		t.Fatalf("all = %+v, %v", all, err)
	}
	zed, err := PlanApps(repo, "zed")
	if err != nil || zed.All || len(zed.Apps) != 1 || zed.Apps[0] != "zed" {
		t.Fatalf("zed = %+v, %v", zed, err)
	}
	if got := strings.Join(zed.OutputLines(), "\n"); got != `apps=["zed"]` {
		t.Errorf("zed output = %q", got)
	}
	if _, err := PlanApps(repo, "no-such-app"); err == nil {
		t.Fatal("unknown app did not fail")
	} else {
		var failure *Failure
		if !errors.As(err, &failure) || failure.Code != "UNKNOWN_APP" || failure.ExitCode != 1 {
			t.Errorf("unknown app error = %#v", err)
		}
	}
	if _, err := PlanApps(repo, "Bad App"); err == nil {
		t.Fatal("unnameable app did not fail")
	} else {
		var failure *Failure
		if errors.As(err, &failure) {
			t.Errorf("unnameable app should not write a classified fragment: %#v", failure)
		}
	}
	font := "font-maple-mono-normal-nl-nf-mono"
	if _, err := PlanApps(repo, font); err == nil {
		t.Fatal("font app did not fail")
	} else {
		var failure *Failure
		if !errors.As(err, &failure) || failure.Code != "DESCRIPTOR_INVALID" {
			t.Errorf("font app error = %#v", err)
		}
	}
	if _, err := PlanApps(repo, ""); err == nil {
		t.Fatal("empty requested app did not fail")
	}
}

func TestPlanBuild(t *testing.T) {
	image := "ghcr.io/edgarcnp/tapbuild-base:2026.12.17.117@sha256:" + strings.Repeat("a", 64)
	repo := repo.Repo{Root: testutil.RepoWithBuilderPin(t, image)}
	t.Setenv("GITHUB_REPOSITORY_OWNER", "Edgarcnp")
	plan, err := PlanBuild(repo, "zed")
	if err != nil {
		t.Fatal(err)
	}
	if plan.BuilderImage != image {
		t.Errorf("builder image = %q, want %q", plan.BuilderImage, image)
	}
	if len(plan.Matrix.Include) != 1 || plan.Matrix.Include[0].Architecture != "amd64" || plan.Matrix.Include[0].Runner != "ubuntu-latest" || plan.Matrix.Include[0].AppImageArch != "x86_64" {
		t.Errorf("matrix = %+v", plan.Matrix)
	}
	if plan.MatrixJSON != `{"include":[{"architecture":"amd64","runner":"ubuntu-latest","appimage_arch":"x86_64"}]}` {
		t.Errorf("matrix JSON = %s", plan.MatrixJSON)
	}
	if _, err := PlanBuild(testRepo(t), "font-maple-mono-normal-nl-nf-mono"); err == nil {
		t.Fatal("font app did not fail")
	}
}

func TestBuilderImagePattern(t *testing.T) {
	sha := strings.Repeat("a", 64)
	if !builderImagePattern.MatchString("ghcr.io/edgarcnp/tapbuild-base:2026.12.17.117@sha256:" + sha) {
		t.Error("valid builder image ref did not match")
	}
	if builderImagePattern.MatchString("ghcr.io/edgarcnp/tapbuild-base:2026x12x17x117@sha256:" + sha) {
		t.Error("builder image ref with non-dot date separators matched")
	}
}

func TestSelectSource(t *testing.T) {
	selected, err := SelectSource(context.Background(), "owner/upstream", "fork", func(context.Context, string) (bool, error) { return true, nil })
	if err != nil || selected != "owner/upstream" {
		t.Errorf("reachable = %q, %v", selected, err)
	}
	selected, err = SelectSource(context.Background(), "owner/upstream", "fork", func(context.Context, string) (bool, error) { return false, nil })
	if err != nil || selected != "fork/upstream" {
		t.Errorf("fallback = %q, %v", selected, err)
	}
	if _, err := SelectSource(context.Background(), "", "fork", nil); err == nil {
		t.Error("empty source repo did not fail")
	}
}

func metadataFor(version, sha string) metadata.Metadata {
	return metadata.Metadata{
		Package:        "zed",
		Version:        version,
		Architecture:   arch.Amd64,
		RepositoryPath: "zed-" + version + ".tar.gz",
		SHA256:         sha,
		Size:           10,
		Repository:     "https://github.com/zed-industries/zed/releases/download/v" + version,
		Path:           nil,
	}
}

func detectOptions(repo repo.Repo, requested string) DetectOptions {
	return DetectOptions{
		Repo:             repo,
		App:              "zed",
		TapDir:           repo.Root,
		SourceDir:        filepath.Join(repo.Root, "source"),
		RequestedVersion: requested,
		Repository:       "edgarcnp/homebrew-tap",
	}
}

func TestDetectBuild(t *testing.T) {
	repo := testRepo(t)
	sha := strings.Repeat("a", 64)
	zedVersion := testutil.CaskVersion(t, "zed")
	requested := zedVersion + ".1"
	result, err := Detect(context.Background(), detectOptions(repo, requested), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, request artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			if request.Architecture != arch.Amd64 || request.RequestedVersion != requested || !request.MetadataOnly {
				t.Errorf("request = %+v", request)
			}
			return artifact.Ready(metadataFor(requested, sha)), nil
		},
		ReleaseExists: func(context.Context, string) (bool, error) { return false, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Version != requested || result.RequestedVersion != requested || result.CaskVersion != zedVersion {
		t.Errorf("result = %+v", result)
	}
	if result.Action != string(gate.ActionBuild) || result.Skipped || result.RepairCask || result.NotReady {
		t.Errorf("gate = %+v", result)
	}
	wantURL := "https://github.com/zed-industries/zed/releases/download/v" + requested + "/zed-" + requested + ".tar.gz"
	if result.UpstreamSHA256Amd64 != sha || result.UpstreamURLAmd64 != wantURL {
		t.Errorf("upstream = %+v", result)
	}
	output, err := result.OutputLines()
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Join(output, "\n")
	for _, want := range []string{
		"version=" + requested,
		"requested_version=" + requested,
		"cask_version=" + zedVersion,
		"action=build",
		"not_ready=false",
		"skipped=false",
		"repair_cask=false",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("output missing %q:\n%s", want, lines)
		}
	}
}

func TestDetectNotReadyAndConflicts(t *testing.T) {
	repo := testRepo(t)
	sha := strings.Repeat("b", 64)
	notReady, err := Detect(context.Background(), detectOptions(repo, "1.33.1"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.NotReady("vendor has not published 1.33.1"), nil
		},
		ReleaseExists: func(context.Context, string) (bool, error) {
			t.Error("release lookup ran for a not-ready resolve")
			return false, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if notReady.Version != "" || !notReady.NotReady || !notReady.Skipped || notReady.Action != "skip" {
		t.Errorf("not-ready = %+v", notReady)
	}

	notReadyErr, err := Detect(context.Background(), detectOptions(repo, "1.33.1"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.ResolveOutcome{}, &artifact.NotReadyError{Message: "not yet"}
		},
	})
	if err != nil || !notReadyErr.NotReady {
		t.Errorf("typed not-ready = %+v, %v", notReadyErr, err)
	}

	_, err = Detect(context.Background(), detectOptions(repo, "1.33.1"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.Ready(metadataFor("1.33.0", sha)), nil
		},
	})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "UPSTREAM_CONFLICT" || failure.ExitCode != 7 || failure.Message != "resolved version does not match the requested version" {
		t.Errorf("conflict = %#v", err)
	}
}

func TestDetectRejectsUnsafeOutputValues(t *testing.T) {
	repo := testRepo(t)
	sha := strings.Repeat("e", 64)
	_, err := Detect(context.Background(), detectOptions(repo, "1.33.1\nversion=evil"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			t.Error("resolve ran for a multi-line requested version")
			return artifact.Ready(metadataFor("1.33.1", sha)), nil
		},
	})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "GUARD_VIOLATION" || failure.ExitCode != 4 {
		t.Errorf("requested version injection = %#v", err)
	}

	metadata := metadataFor("1.33.1", sha)
	metadata.Repository = "https://example.com\nversion=evil"
	_, err = Detect(context.Background(), detectOptions(repo, "1.33.1"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.Ready(metadata), nil
		},
		ReleaseExists: func(context.Context, string) (bool, error) { return false, nil },
	})
	if !errors.As(err, &failure) || failure.Code != "GUARD_VIOLATION" || failure.ExitCode != 4 {
		t.Errorf("metadata injection = %#v", err)
	}
}

func TestDetectGuardAndReleaseFailure(t *testing.T) {
	repo := testRepo(t)
	sha := strings.Repeat("c", 64)
	_, err := Detect(context.Background(), detectOptions(repo, "bad version"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.Ready(metadataFor("bad version", sha)), nil
		},
	})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "GUARD_VIOLATION" || failure.ExitCode != 4 || failure.Message != "requested version is not tag-safe" {
		t.Errorf("guard = %#v", err)
	}
	_, err = Detect(context.Background(), detectOptions(repo, "1.33.1"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.Ready(metadataFor("1.33.1", sha)), nil
		},
		ReleaseExists: func(context.Context, string) (bool, error) { return false, errors.New("gh failed") },
	})
	if !errors.As(err, &failure) || failure.Code != "UPSTREAM_UNAVAILABLE" || failure.ExitCode != 3 || failure.Message != "could not determine whether release zed-v1.33.1 exists" {
		t.Errorf("release lookup = %#v", err)
	}
}

func TestDetectRefreshAndForce(t *testing.T) {
	repo := testRepo(t)
	sha := strings.Repeat("d", 64)
	refreshed := false
	result, err := Detect(context.Background(), detectOptions(repo, "1.33.1"), DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.Ready(metadataFor("1.33.1", sha)), nil
		},
		ReleaseExists: func(context.Context, string) (bool, error) { return true, nil },
		RefreshCask: func(context.Context, string, string) (string, bool, error) {
			refreshed = true
			return "1.33.1", true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !refreshed || result.CaskVersion != "1.33.1" || !result.Skipped || result.RepairCask {
		t.Errorf("refresh = %+v", result)
	}
	forced, err := Detect(context.Background(), DetectOptions{
		Repo:             repo,
		App:              "zed",
		RequestedVersion: "1.33.0",
		ForceBuild:       true,
	}, DetectDeps{
		Resolve: func(_ *descriptor.AppImageDescriptor, _ artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
			return artifact.Ready(metadataFor("1.33.0", sha)), nil
		},
		ReleaseExists: func(context.Context, string) (bool, error) { return true, nil },
	})
	if err != nil || forced.Action != "build" || forced.Skipped {
		t.Errorf("force = %+v, %v", forced, err)
	}
}

func TestPlanPublishRollback(t *testing.T) {
	if plan := PlanPublishRollback("zed-v1", false, true, true); plan.Action != "none" || !strings.Contains(plan.Message, "did not create release") {
		t.Errorf("not created = %+v", plan)
	}
	if plan := PlanPublishRollback("zed-v1", true, true, true); plan.Action != "delete-release" {
		t.Errorf("release exists = %+v", plan)
	}
	if plan := PlanPublishRollback("zed-v1", true, false, true); plan.Action != "delete-tag" {
		t.Errorf("tag only = %+v", plan)
	}
	if plan := PlanPublishRollback("zed-v1", true, false, false); plan.Action != "none" {
		t.Errorf("gone = %+v", plan)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWriteRunReportStates(t *testing.T) {
	dir := t.TempDir()
	base := ReportOptions{
		RequestedApp: "zed",
		RunID:        10,
		RunAttempt:   1,
		FragmentsDir: filepath.Join(dir, "report-codes"),
		Output:       filepath.Join(dir, "run-report.json"),
		PublicOutput: filepath.Join(dir, "run-report-public.json"),
		RequestID:    "req-123",
	}
	success, err := WriteRunReport(base)
	if err != nil {
		t.Fatal(err)
	}
	if success.Record.Phase != "succeeded" || success.Record.Stage != "publish" || success.Record.Message != "run completed" || success.Record.RequestID == nil || *success.Record.RequestID != "req-123" {
		t.Errorf("success = %+v", success.Record)
	}
	publicData, err := os.ReadFile(base.PublicOutput)
	if err != nil {
		t.Fatal(err)
	}
	var public map[string]any
	if err := json.Unmarshal(publicData, &public); err != nil {
		t.Fatal(err)
	}
	if public["request_id"] != nil {
		t.Errorf("public request_id = %v", public["request_id"])
	}

	skippedOpts := base
	skippedOpts.Skipped = true
	skippedOpts.NotReady = true
	skippedOpts.Reason = "not-ready: no artifact"
	skipped, err := WriteRunReport(skippedOpts)
	if err != nil {
		t.Fatal(err)
	}
	if skipped.Record.Phase != "skipped" || skipped.Record.Stage != "detect" || skipped.Record.Reason != "not-ready" || skipped.Record.Message != "not-ready: no artifact" {
		t.Errorf("skipped = %+v", skipped.Record)
	}

	repairOpts := base
	repairOpts.RepairCask = true
	repair, err := WriteRunReport(repairOpts)
	if err != nil {
		t.Fatal(err)
	}
	if repair.Record.Phase != "succeeded" || repair.Record.Stage != "pin-cask" || repair.Record.Message != "cask pin caught up to the published release" {
		t.Errorf("repair = %+v", repair.Record)
	}
}

func TestWriteRunReportFragments(t *testing.T) {
	dir := t.TempDir()
	fragments := filepath.Join(dir, "report-codes")
	writeFile(t, filepath.Join(fragments, "b", "report-code.json"), `{"code":"UPDATER_RESIDUAL","message":"second"}`)
	writeFile(t, filepath.Join(fragments, "a", "report-code.json"), `{"code":"BUILD_FAILED","message":"first","stage":"build","evidence":{"http_status":"503"}}`)
	writeFile(t, filepath.Join(fragments, "a", "other.json"), "{}")
	output := filepath.Join(dir, "run-report.json")
	result, err := WriteRunReport(ReportOptions{
		RequestedApp:    "zed",
		DetectedApp:     "vscode",
		RunID:           10,
		RunAttempt:      1,
		BuildResult:     "failure",
		PublishResult:   "skipped",
		PinCaskResult:   "skipped",
		FragmentsDir:    fragments,
		DownloadOutcome: "success",
		Output:          output,
		ResolvedVersion: "1.33.1",
		CaskVersion:     "1.33.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Record.App != "vscode" || result.Record.Phase != "failed" || result.Record.Stage != "build" || result.Record.Code != "BUILD_FAILED" || result.Record.Message != "first" {
		t.Errorf("record = %+v", result.Record)
	}
	if result.Record.Evidence["http_status"] != "503" {
		t.Errorf("evidence = %v", result.Record.Evidence)
	}
	if len(result.Landed) != 2 {
		t.Errorf("landed = %v", result.Landed)
	}

	fallbackDir := t.TempDir()
	fallback, err := WriteRunReport(ReportOptions{
		RequestedApp:      "zed",
		RunID:             10,
		RunAttempt:        1,
		BuildResult:       "failure",
		PublishResult:     "skipped",
		PinCaskResult:     "skipped",
		FragmentsDir:      filepath.Join(fallbackDir, "report-codes"),
		DownloadOutcome:   "failure",
		DetectFailureCode: "success",
		Output:            filepath.Join(fallbackDir, "run-report.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if fallback.Record.Code != "UNCLASSIFIED" || fallback.Record.Stage != "build" || fallback.Record.Message != "build job failure; see the run log" {
		t.Errorf("fallback = %+v", fallback.Record)
	}
	if len(fallback.Warnings) != 3 {
		t.Errorf("warnings = %v", fallback.Warnings)
	}
	publishOnly, err := WriteRunReport(ReportOptions{
		RequestedApp:  "zed",
		RunID:         10,
		RunAttempt:    1,
		PublishResult: "failure",
		FragmentsDir:  filepath.Join(fallbackDir, "absent"),
		Output:        filepath.Join(fallbackDir, "publish.json"),
	})
	if err != nil || publishOnly.Record.Code != "PUBLISH_FAILED" {
		t.Errorf("publish fallback = %+v, %v", publishOnly.Record, err)
	}
}

func TestFindFragmentsSkipsSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "outside.json")
	writeFile(t, target, `{"code":"UPDATER_RESIDUAL","message":"outside"}`)
	fragments := filepath.Join(dir, "report-codes")
	if err := os.MkdirAll(fragments, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(fragments, "report-code.json")); err != nil {
		t.Fatal(err)
	}
	if found := FindFragments(fragments); len(found) != 0 {
		t.Errorf("symlinked fragment was followed: %v", found)
	}
	record, err := WriteRunReport(ReportOptions{
		RequestedApp:    "zed",
		RunID:           10,
		RunAttempt:      1,
		BuildResult:     "failure",
		PublishResult:   "skipped",
		PinCaskResult:   "skipped",
		FragmentsDir:    fragments,
		DownloadOutcome: "success",
		Output:          filepath.Join(dir, "run-report.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if record.Record.Code != "UNCLASSIFIED" {
		t.Errorf("symlinked fragment changed the verdict: %+v", record.Record)
	}
}

func TestCheckAll(t *testing.T) {
	result, err := CheckAll(testRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Checked) == 0 || len(result.Problems) != 0 || len(result.Warnings) != 0 {
		t.Errorf("check = %+v", result)
	}
}
