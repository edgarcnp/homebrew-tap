package contract

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/report"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

func readContractFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func workflowStepBody(t *testing.T, text, name string) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	start := -1
	for index, line := range lines {
		if strings.Contains(line, "- name: "+name) {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("no %q step", name)
	}
	boundary := regexp.MustCompile(`^ {0,6}\S`)
	body := []string{}
	for index := start; index < len(lines); index++ {
		if index > start && boundary.MatchString(lines[index]) {
			break
		}
		body = append(body, lines[index])
	}
	return strings.Join(body, "\n")
}

type contractSource struct {
	path string
	text string
}

func emittingSources(t *testing.T, root string) []contractSource {
	t.Helper()
	roots := []string{
		filepath.Join(root, ".github"),
		filepath.Join(root, "packaging", "internal"),
	}
	skip := filepath.Join(root, "packaging", "internal", "report")
	sources := []contractSource{}
	for _, base := range roots {
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path == skip {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(entry.Name(), "_test.go") {
				return nil
			}
			switch filepath.Ext(entry.Name()) {
			case ".yml", ".sh", ".go":
			default:
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sources = append(sources, contractSource{path: path, text: string(data)})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return sources
}

func captureAll(sources []contractSource, pattern string) []string {
	re := regexp.MustCompile(pattern)
	found := []string{}
	for _, source := range sources {
		for _, match := range re.FindAllStringSubmatch(source.text, -1) {
			if len(match) > 1 {
				found = append(found, match[1])
			}
		}
	}
	return found
}

func TestWorkflowFailureSites(t *testing.T) {
	root := testutil.RepoRoot(t)
	sources := emittingSources(t, root)
	workflows := []contractSource{}
	for _, source := range sources {
		if strings.HasPrefix(source.path, filepath.Join(root, ".github")+string(filepath.Separator)) {
			workflows = append(workflows, source)
		}
	}

	codes := []string{}
	for _, pattern := range []string{
		`"code":"([A-Z_]+)"`,
		`--code\s+([A-Z_]+)\b`,
		`\bcode="([A-Z_]+)"`,
		`\bfailure\("([A-Z_]+)"`,
		`report\.FailureCode\("([A-Z_]+)"\)`,
	} {
		codes = append(codes, captureAll(sources, pattern)...)
	}
	if len(codes) == 0 {
		t.Fatal("expected classified failure sites")
	}
	for _, code := range codes {
		if _, ok := report.FailureCodes[report.FailureCode(code)]; !ok {
			t.Errorf("writes unknown failure code %s", code)
		}
	}

	stages := append([]string{}, captureAll(sources, `"stage":"([a-z-]+)"`)...)
	stages = append(stages, captureAll(workflows, `--stage\s+([a-z][a-z-]*)\b`)...)
	if len(stages) == 0 {
		t.Fatal("expected fragment stages")
	}
	knownStage := map[string]bool{}
	for _, stage := range report.ReportStages {
		knownStage[stage] = true
	}
	for _, stage := range stages {
		if !knownStage[stage] {
			t.Errorf("writes unknown stage %s", stage)
		}
	}
	for _, expected := range []string{"plan", "toolchain"} {
		found := false
		for _, stage := range stages {
			if stage == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no failure site reports the %s stage", expected)
		}
	}

	combined := strings.Builder{}
	for _, source := range sources {
		combined.WriteString(source.text)
		combined.WriteString("\n")
	}
	tokenRe := regexp.MustCompile(`\b[A-Z][A-Z0-9_]{3,}\b`)
	tokens := map[string]bool{}
	for _, token := range tokenRe.FindAllString(combined.String(), -1) {
		tokens[token] = true
	}
	for code := range report.FailureCodes {
		if !tokens[string(code)] {
			t.Errorf("failure code %s has no emitting site", code)
		}
	}

	apps := descriptor.ListApps(repo.Repo{Root: root}, "")
	for _, app := range apps {
		for _, other := range apps {
			if other != app && strings.HasPrefix(other, app+"-") {
				t.Errorf("%s would match the fragment pattern of %s", other, app)
			}
		}
	}
}

func TestFragmentPickupContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	workflow := readContractFile(t, root, ".github/workflows/build-appimage.yml")
	body := workflowStepBody(t, workflow, "Write the run record")
	for _, want := range []string{
		`tapbuild ci "${args[@]}"`,
		"--fragments-dir report-codes",
		`--download-outcome "${DOWNLOAD_OUTCOME}"`,
		`--detect-failure-code "${DETECT_FAILURE_CODE}"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Write the run record missing %q", want)
		}
	}
	if !regexp.MustCompile(`args=\(report `).MatchString(body) {
		t.Error("Write the run record does not call report args")
	}

	source := readContractFile(t, root, "packaging/internal/ci/report.go")
	for _, pattern := range []string{
		`filepath\.WalkDir\(`,
		`entry\.Name\(\) == "report-code\.json"`,
		`sort\.Strings\(found\)`,
		"the detect job uploaded a failure code, but none arrived",
		"the build job failed, but no failure code arrived",
		"failure-code download outcome: %s; files found: %d",
	} {
		if !regexp.MustCompile(pattern).MatchString(source) {
			t.Errorf("report.go missing %q", pattern)
		}
	}
}

func TestRecordDeliveryContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	action := readContractFile(t, root, ".github/actions/deliver-report/action.yml")
	mustMatch := func(label, pattern, text string) {
		t.Helper()
		if !regexp.MustCompile(pattern).MatchString(text) {
			t.Errorf("%s: missing %s", label, pattern)
		}
	}
	mustNotMatch := func(label, pattern, text string) {
		t.Helper()
		if regexp.MustCompile(pattern).MatchString(text) {
			t.Errorf("%s: matched forbidden %s", label, pattern)
		}
	}

	loop := strings.Index(action, "for attempt in 1 2 3")
	token := strings.Index(action, "audience=api.edgarcnp.dev")
	if loop < 0 {
		t.Fatal("deliver-report has no retry loop")
	}
	if token <= loop {
		t.Error("deliver-report must fetch a token inside the retry loop")
	}
	for _, want := range []string{"ACTIONS_ID_TOKEN_REQUEST_URL", "ACTIONS_ID_TOKEN_REQUEST_TOKEN"} {
		if !strings.Contains(action, want) {
			t.Errorf("deliver-report missing %s", want)
		}
	}
	traceOff := strings.Index(action, "set +x")
	if traceOff < 0 || traceOff >= token {
		t.Error("deliver-report traces the OIDC token")
	}
	for _, pattern := range []string{
		`--data-binary "@\${REPORT_BODY\}"`,
		`REPORT_BODY: \$\{\{ inputs\.body \}\}`,
		`https://api\.edgarcnp\.dev/v1/homebrew/tap/event`,
		"Content-Type: application/json",
		`Authorization: Bearer \${id_token\}`,
		"for attempt in 1 2 3",
		"--dump-header",
		"(?i)retry-after",
		`retry_after > 120`,
		`413\|415\|422`,
		`4\?\?\)\n\s+echo "::warning::API rejected the run report`,
	} {
		mustMatch("deliver-report", pattern, action)
	}
	throttled := strings.Index(action, "429)")
	auth := strings.Index(action, "401)")
	permanent := strings.Index(action, "4??)")
	if auth < 0 || throttled < 0 || permanent <= throttled {
		t.Error("deliver-report retry arms are out of order")
	}
	mustMatch("deliver-report", `(?s)401\).*?not retrying`, action)

	for _, call := range []struct {
		file string
		step string
		body string
	}{
		{".github/workflows/build.yml", "Deliver the accepted report to the API", "accepted-report.json"},
		{".github/workflows/build.yml", "Deliver the run record to the API", "run-report.json"},
		{".github/workflows/build-appimage.yml", "Deliver the run record to the API", "run-report.json"},
	} {
		text := workflowStepBody(t, readContractFile(t, root, call.file), call.step)
		mustMatch(call.file, "continue-on-error: true", text)
		mustMatch(call.file, `uses: \./\.github/actions/deliver-report`, text)
		mustMatch(call.file, `body: \$\{\{ runner\.temp \}\}/`+regexp.QuoteMeta(call.body), text)
	}

	for _, write := range []struct {
		file string
		step string
	}{
		{".github/workflows/build.yml", "Report accepted"},
		{".github/workflows/build.yml", "Write the run record"},
		{".github/workflows/build-appimage.yml", "Write the run record"},
	} {
		text := workflowStepBody(t, readContractFile(t, root, write.file), write.step)
		off := strings.Index(text, "set +x")
		correlation := strings.Index(text, "--request-id")
		if off < 0 || correlation < 0 || off >= correlation {
			t.Errorf("%s %s traces request_id before disabling xtrace", write.file, write.step)
		}
		if !strings.Contains(text, `--request-id "${REQUEST_ID}"`) {
			t.Errorf("%s %s does not pass the correlation id", write.file, write.step)
		}
	}
	build := readContractFile(t, root, ".github/workflows/build.yml")
	appimage := readContractFile(t, root, ".github/workflows/build-appimage.yml")
	for name, text := range map[string]string{"build.yml": build, "build-appimage.yml": appimage} {
		mustMatch(name, `--public-output "\${RUNNER_TEMP\}/run-report-public\.json"`, text)
		mustMatch(name, `--output "\${RUNNER_TEMP\}/run-report\.json"`, text)
		mustNotMatch(name, `path:.*run-report\.json`, text)
		mustMatch(name, `path: \$\{\{ runner\.temp \}\}/run-report-public\.json`, text)
	}

	plan := readContractFile(t, root, "packaging/internal/ci/plan.go")
	if !strings.Contains(plan, "guard.AppID.MatchString(requested)") {
		t.Error("plan.go must gate namable unknown apps with guard.AppID")
	}
	if guard.AppIDPattern != "^[a-z0-9][a-z0-9-]{0,63}$" {
		t.Errorf("guard.AppIDPattern = %q", guard.AppIDPattern)
	}
}

func TestGPGSigningIdentityContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	action := readContractFile(t, root, ".github/actions/import-gpg/action.yml")
	if !regexp.MustCompile(`GPG_PRIVATE_KEY: \$\{\{ inputs\.gpg_private_key \}\}`).MatchString(action) {
		t.Error("import-gpg must pass the key through env")
	}
	traceOff := strings.Index(action, "set +x")
	importLine := strings.Index(action, `echo "${GPG_PRIVATE_KEY}" | gpg --batch --import`)
	if traceOff < 0 || importLine < 0 || importLine <= traceOff {
		t.Error("import-gpg must disable xtrace before importing the key")
	}
	run := action[strings.Index(action, "run: |"):]
	if strings.Contains(run, "${{") {
		t.Error("the run script must not interpolate action inputs")
	}
	if regexp.MustCompile(`gpg[^\n]*--passphrase`).MatchString(run) {
		t.Error("the key must not be passed on the command line")
	}
	for _, caller := range []struct {
		file string
		key  string
	}{
		{".github/actions/update-cask/action.yml", `gpg_private_key: ${{ inputs.gpg_private_key }}`},
		{".github/workflows/builder.yml", `gpg_private_key: ${{ secrets.GPG_PRIVATE_KEY }}`},
		{".github/workflows/publish.yml", `gpg_private_key: ${{ secrets.GPG_PRIVATE_KEY }}`},
	} {
		text := readContractFile(t, root, caller.file)
		if !strings.Contains(text, "uses: ./.github/actions/import-gpg") {
			t.Errorf("%s does not use import-gpg", caller.file)
		}
		if !strings.Contains(text, caller.key) {
			t.Errorf("%s does not pass the signing key", caller.file)
		}
		if strings.Contains(text, "gpg --batch --import") {
			t.Errorf("%s still imports the key inline", caller.file)
		}
	}
}

func TestBuildWorkflowContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	workflow := readContractFile(t, root, ".github/workflows/build-appimage.yml")
	entry := readContractFile(t, root, ".github/workflows/build.yml")
	setup := readContractFile(t, root, ".github/actions/setup-packaging/action.yml")

	if !regexp.MustCompile(`bash packaging/scripts/setup-tapbuild\.sh \.`).MatchString(setup) {
		t.Error("setup-packaging does not build tapbuild")
	}
	for _, want := range []string{
		`TAPBUILD_REPO_ROOT=${PWD}`,
		`echo "${PWD}/packaging/bin" >> "${GITHUB_PATH}"`,
	} {
		if !strings.Contains(setup, want) {
			t.Errorf("setup-packaging missing %q", want)
		}
	}
	if !strings.Contains(workflow, "uses: ./tap/.github/actions/setup-packaging") {
		t.Error("build workflow does not use setup-packaging")
	}

	resolve := workflowStepBody(t, workflow, "Resolve the requested version and gate")
	for _, want := range []string{
		`--tap "${GITHUB_WORKSPACE}/tap"`,
		`--source-dir "${GITHUB_WORKSPACE}/source"`,
		`args=(detect --app "${APP_ID}"`,
		`--requested-version "${REQUESTED_VERSION}"`,
		"args+=(--force-build)",
		`tapbuild ci "${args[@]}" >> "${GITHUB_OUTPUT}"`,
	} {
		if !strings.Contains(resolve, want) {
			t.Errorf("resolve step missing %q", want)
		}
	}
	cleaned := strings.NewReplacer(
		`${GITHUB_WORKSPACE}/tap`, "",
		`${GITHUB_WORKSPACE}/source`, "",
	).Replace(resolve)
	relativeRe := regexp.MustCompile(`(^|[\s"'(=])tap/`)
	gitRe := regexp.MustCompile(`\bgit -C tap\b`)
	for _, line := range strings.Split(cleaned, "\n") {
		trimmed := strings.TrimSpace(line)
		if relativeRe.MatchString(trimmed) || gitRe.MatchString(trimmed) {
			t.Errorf("relative tap path in resolve step: %s", trimmed)
		}
	}
	for _, want := range []string{
		`NOT_READY: ${{ needs.detect.outputs.not_ready }}`,
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("workflow missing %q", want)
		}
	}
	for _, want := range []string{
		`requested_version: ${{ inputs.requested_version }}`,
		`force_build: ${{ inputs.force_build }}`,
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("build.yml missing %q", want)
		}
	}
	build := workflowStepBody(t, workflow, "Build AppImage")
	for _, want := range []string{
		`TAPBUILD_BIN: ${{ github.workspace }}/tap/packaging/bin/tapbuild`,
		`TAPBUILD_FAILURE_OUT: ${{ github.workspace }}/report-code.json`,
		`GH_TOKEN: ${{ github.token }}`,
	} {
		if !strings.Contains(build, want) {
			t.Errorf("Build AppImage missing %q", want)
		}
	}
	for _, want := range []string{
		`appimage="${GITHUB_WORKSPACE}/tap/dist/${ASSET_PREFIX}-${PACKAGE_VERSION}-${{ matrix.appimage_arch }}.AppImage"`,
		`path: tap/dist/${{ needs.detect.outputs.asset_prefix }}-${{ needs.detect.outputs.version }}-${{ matrix.appimage_arch }}.AppImage`,
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("workflow missing %q", want)
		}
	}
	if strings.Contains(workflow, "source/dist") {
		t.Error("workflow still reads source/dist, but tapbuild writes dist under TAPBUILD_REPO_ROOT")
	}
}

func TestGoToolchainCacheContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	for _, file := range []string{
		".github/actions/setup-packaging/action.yml",
		".github/workflows/tests.yml",
		".github/workflows/cask-smoke.yml",
	} {
		text := readContractFile(t, root, file)
		for _, want := range []string{
			"actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0",
			"actions/cache/save@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0",
			"path: ${{ runner.temp }}/tapbuild-go-${{ steps.go-toolchain.outputs.version }}",
			"key: ${{ runner.os }}-${{ runner.arch }}-tapbuild-go-${{ steps.go-toolchain.outputs.version }}",
			"steps.go-cache.outputs.cache-hit != 'true'",
			"github.event.pull_request.head.repo.full_name == github.repository",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", file, want)
			}
		}
	}
	tests := readContractFile(t, root, ".github/workflows/tests.yml")
	engineIndex := strings.Index(tests, "  go-engine:")
	if engineIndex < 0 {
		t.Fatal("tests.yml has no go-engine job")
	}
	if !strings.Contains(tests[engineIndex:], "uses: ./.github/actions/setup-packaging") {
		t.Error("go-engine does not use the caching setup-packaging action")
	}
}

func TestGoBuildCacheContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	cachePath := "path: ${{ runner.temp }}/tapbuild-gocache-${{ steps.go-toolchain.outputs.version }}"
	cacheKey := "key: ${{ runner.os }}-${{ runner.arch }}-tapbuild-gocache-${{ steps.go-toolchain.outputs.version }}"
	cacheEnv := "GOCACHE: ${{ runner.temp }}/tapbuild-gocache-${{ steps.go-toolchain.outputs.version }}"
	for _, file := range []string{
		".github/actions/setup-packaging/action.yml",
		".github/workflows/tests.yml",
		".github/workflows/cask-smoke.yml",
	} {
		text := readContractFile(t, root, file)
		for _, want := range []string{
			"actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0",
			"actions/cache/save@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0",
			cachePath,
			cacheKey,
			cacheEnv,
			"steps.go-build-cache.outputs.cache-hit != 'true'",
			"github.event.pull_request.head.repo.full_name == github.repository",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", file, want)
			}
		}
	}
	setup := readContractFile(t, root, ".github/actions/setup-packaging/action.yml")
	if !strings.Contains(setup, `echo "GOCACHE=${GOCACHE}" >> "${GITHUB_ENV}"`) {
		t.Error("setup-packaging does not export GOCACHE to later steps")
	}
	tests := readContractFile(t, root, ".github/workflows/tests.yml")
	if !strings.Contains(workflowStepBody(t, tests, "Check packaging tools"), cacheEnv) {
		t.Error("test-bot does not build with the Go build cache")
	}
	caskSmoke := readContractFile(t, root, ".github/workflows/cask-smoke.yml")
	if !strings.Contains(workflowStepBody(t, caskSmoke, "Build the packaging CLI"), cacheEnv) {
		t.Error("cask-smoke does not build with the Go build cache")
	}
}

func TestTestsWorkflowLintSetupContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	tests := readContractFile(t, root, ".github/workflows/tests.yml")
	shellcheck := workflowStepBody(t, tests, "Shellcheck packaging scripts")
	for _, want := range []string{
		"if ! command -v shellcheck >/dev/null 2>&1 ||",
		"! command -v gpg >/dev/null 2>&1 ||",
		"! command -v gpgv >/dev/null 2>&1",
		"then",
		"apt-get install -y shellcheck gnupg",
	} {
		if !strings.Contains(shellcheck, want) {
			t.Errorf("shellcheck step missing %q", want)
		}
	}
	actionlint := workflowStepBody(t, tests, "Actionlint workflow lint")
	if !regexp.MustCompile(`ACTIONLINT_VERSION="\d+\.\d+\.\d+"`).MatchString(actionlint) {
		t.Error("actionlint step does not pin ACTIONLINT_VERSION")
	}
	if !regexp.MustCompile(`ACTIONLINT_SHA256="[0-9a-f]{64}"`).MatchString(actionlint) {
		t.Error("actionlint step does not pin ACTIONLINT_SHA256")
	}
	checksumAt := strings.Index(actionlint, "sha256sum -c")
	extractAt := strings.Index(actionlint, "tar -C /tmp -xzf")
	if checksumAt < 0 || extractAt < 0 || checksumAt > extractAt {
		t.Error("actionlint step must verify the tarball before extracting it")
	}
	if !strings.Contains(actionlint, `echo "${ACTIONLINT_SHA256}  /tmp/actionlint.tar.gz" | sha256sum -c -`) {
		t.Error("actionlint step does not verify the pinned tarball SHA-256")
	}
}

func TestReleaseAndBuilderPinningHardening(t *testing.T) {
	root := testutil.RepoRoot(t)
	updateCask := readContractFile(t, root, ".github/actions/update-cask/action.yml")
	download := strings.Index(updateCask, "gh release download")
	freshFetch := strings.Index(updateCask, `fresh_release_json="$(gh api`)
	if download < 0 || freshFetch < 0 || freshFetch < download {
		t.Error("update-cask must re-fetch the release after downloading assets")
	}
	for _, want := range []string{
		`fresh_release_id`,
		`release_id`,
		`uploader}" != "github-actions[bot]"`,
		`digest}" != "${computed}"`,
		`computed="sha256:$(sha256sum`,
	} {
		if !strings.Contains(updateCask, want) {
			t.Errorf("update-cask missing post-download check %q", want)
		}
	}
	builder := readContractFile(t, root, ".github/workflows/builder.yml")
	pinStep := workflowStepBody(t, builder, "Commit and push the pin")
	if !strings.Contains(pinStep, "git fetch origin main") || !strings.Contains(pinStep, "git rev-parse origin/main") || !strings.Contains(pinStep, `"${GITHUB_SHA}"`) {
		t.Error("builder pin step must compare origin/main with GITHUB_SHA")
	}
	if strings.Contains(pinStep, "git rebase") {
		t.Error("builder pin step must not rebase an image built for an older commit onto newer main")
	}
	if strings.Index(pinStep, "git fetch origin main") > strings.Index(pinStep, "git push origin HEAD:main") {
		t.Error("builder pin step must check main before pushing")
	}
}

func TestWorkflowSecretAndActionHardening(t *testing.T) {
	root := testutil.RepoRoot(t)
	report := readContractFile(t, root, ".github/actions/deliver-report/action.yml")
	tokenFailure := regexp.MustCompile(`(?s)could not obtain an OIDC token.*?continue`).MatchString(report)
	if !tokenFailure {
		t.Error("deliver-report must retry the next attempt when OIDC token acquisition fails")
	}
	if strings.Contains(report, "API response body (first 512 bytes)") {
		t.Error("deliver-report must not log API response bodies")
	}
	setup := readContractFile(t, root, ".github/actions/setup-packaging/action.yml")
	if !regexp.MustCompile(`\^\[0-9\]\+\\\.\[0-9\]\+`).MatchString(setup) {
		t.Error("setup-packaging must validate the go.mod Go version before using it")
	}
	buildStart := strings.Index(setup, "- name: Build the packaging CLI")
	if buildStart < 0 {
		t.Fatal("setup-packaging has no Build the packaging CLI step")
	}
	buildStep := setup[buildStart:]
	if end := strings.Index(buildStep[len("- name:"):], "\n    - "); end >= 0 {
		buildStep = buildStep[:len("- name:")+end]
	}
	if !strings.Contains(buildStep, "TOOLCHAIN_VERSION: ${{ steps.go-toolchain.outputs.version }}") {
		t.Error("setup-packaging must pass the toolchain version through env")
	}
	runStart := strings.Index(buildStep, "run: |")
	if runStart < 0 {
		t.Fatal("setup-packaging Build step has no run script")
	}
	if strings.Contains(buildStep[runStart:], "${{") {
		t.Error("setup-packaging run script must not interpolate the toolchain version")
	}
	cleanup := readContractFile(t, root, ".github/workflows/cleanup.yml")
	if !strings.Contains(cleanup, `gh release delete --repo "${GITHUB_REPOSITORY}" --yes --cleanup-tag -- "${tag}"`) {
		t.Error("cleanup must put -- before the release tag")
	}
	caskSmoke := readContractFile(t, root, ".github/workflows/cask-smoke.yml")
	if strings.Contains(caskSmoke, "--privileged") {
		t.Error("cask-smoke must not run the cask install container privileged")
	}
	publish := readContractFile(t, root, ".github/workflows/publish.yml")
	if !strings.Contains(publish, "Require main") {
		t.Error("publish must guard secrets behind a main-ref check")
	}
}
