package descriptor_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

const fontApp = "font-maple-mono-normal-nl-nf-mono"

func testRepo(t *testing.T) repo.Repo {
	t.Helper()
	return repo.Repo{Root: testutil.RepoRoot(t)}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	return testutil.ContractFixture(t, name)
}

func TestGoldenDescriptorExample(t *testing.T) {
	repo := testRepo(t)
	loaded, err := descriptor.LoadDescriptor(repo, "zed")
	if err != nil {
		t.Fatal(err)
	}
	pretty, err := descriptor.MarshalPretty(loaded)
	if err != nil {
		t.Fatal(err)
	}
	want := fixture(t, "descriptor-example.json")
	if !bytes.Equal(pretty, want) {
		t.Errorf("descriptor-example mismatch:\n got: %s\nwant: %s", pretty, want)
	}
}

func TestAppImageDescriptorRejectsUnknownBranches(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "artifact",
			raw:  `{"kind":"appimage","artifact":{"kind":"ftp"},"payload":{"kind":"deb-tree","tree":"usr/bin"}}`,
			want: "Unknown artifact kind: ftp",
		},
		{
			name: "payload",
			raw:  `{"kind":"appimage","artifact":{"kind":"github-release"},"payload":{"kind":"tar"}}`,
			want: "Unknown payload kind: tar",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var app descriptor.AppImageDescriptor
			err := json.Unmarshal([]byte(tc.raw), &app)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestDescriptorArtifactBranches(t *testing.T) {
	repo := testRepo(t)
	app, err := descriptor.LoadAppImageDescriptor(repo, "zed")
	if err != nil {
		t.Fatal(err)
	}
	appArtifact, err := app.DescriptorArtifact()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := appArtifact.(*descriptor.GitHubReleaseArtifact); !ok {
		t.Errorf("app artifact = %T", appArtifact)
	}
	loaded, err := descriptor.LoadDescriptor(repo, fontApp)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DescriptorKind() != descriptor.KindFont || loaded.DescriptorID() != fontApp || loaded.DescriptorCask() != fontApp {
		t.Errorf("font identity = (%s, %s, %s)", loaded.DescriptorKind(), loaded.DescriptorID(), loaded.DescriptorCask())
	}
	fontArtifact, err := loaded.DescriptorArtifact()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fontArtifact.(*descriptor.GitHubReleaseArtifact); !ok {
		t.Errorf("font artifact = %T", fontArtifact)
	}
}

func TestGoldenDescriptorEnv(t *testing.T) {
	repo := testRepo(t)
	zed, err := descriptor.LoadAppImageDescriptor(repo, "zed")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ format, file string }{{"env", "descriptor-example.env"}, {"output", "descriptor-example.output"}} {
		lines := descriptor.DescriptorLines(zed, tc.format)
		got := strings.Join(lines, "\n") + "\n"
		want := string(fixture(t, tc.file))
		if got != want {
			t.Errorf("%s mismatch:\n got: %q\nwant: %q", tc.file, got, want)
		}
	}
}

func TestGoldenSchema(t *testing.T) {
	got, err := descriptor.MarshalPretty(descriptor.DescriptorJSONSchema())
	if err != nil {
		t.Fatal(err)
	}
	want := fixture(t, "descriptor-schema.json")
	if !bytes.Equal(got, want) {
		// Semantic equality is the contract; report first differing byte and semantic result.
		t.Logf("schema bytes differ: got %d bytes, want %d bytes", len(got), len(want))
		var gotValue, wantValue any
		if err := json.Unmarshal(got, &gotValue); err != nil {
			t.Fatalf("generated schema invalid JSON: %v", err)
		}
		if err := json.Unmarshal(want, &wantValue); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotValue, wantValue) {
			gs, _ := json.MarshalIndent(gotValue, "", "  ")
			ws, _ := json.MarshalIndent(wantValue, "", "  ")
			linesG := strings.Split(string(gs), "\n")
			linesW := strings.Split(string(ws), "\n")
			for i := 0; i < len(linesG) && i < len(linesW); i++ {
				if linesG[i] != linesW[i] {
					t.Fatalf("schema semantic mismatch at line %d:\n got: %s\nwant: %s", i+1, linesG[i], linesW[i])
				}
			}
			t.Fatalf("schema semantic mismatch: got %d lines, want %d", len(linesG), len(linesW))
		}
	}
}

func TestCorpusLoading(t *testing.T) {
	repo := testRepo(t)
	all := descriptor.ListApps(repo, "")
	if len(all) == 0 {
		t.Fatal("expected apps")
	}
	if !sort.StringsAreSorted(all) {
		t.Errorf("apps not sorted: %v", all)
	}
	appImages := descriptor.ListApps(repo, "appimage")
	fonts := descriptor.ListApps(repo, "font")
	if !reflect.DeepEqual(fonts, []string{fontApp}) {
		t.Errorf("fonts = %v", fonts)
	}
	for _, app := range appImages {
		if app == fontApp {
			t.Errorf("font leaked into appimage list")
		}
	}
	if len(appImages)+len(fonts) != len(all) {
		t.Errorf("kind lists do not partition all: %d+%d != %d", len(appImages), len(fonts), len(all))
	}
	for _, app := range all {
		loaded, err := descriptor.LoadDescriptor(repo, app)
		if err != nil {
			t.Fatalf("LoadDescriptor(%s): %v", app, err)
		}
		if loaded.DescriptorID() != app {
			t.Errorf("%s id = %s", app, loaded.DescriptorID())
		}
		if resolved := descriptor.ResolveApp(repo, app); resolved == nil || *resolved != app {
			t.Errorf("ResolveApp(%s) = %v", app, resolved)
		}
	}
	for _, app := range appImages {
		appImage, err := descriptor.LoadAppImageDescriptor(repo, app)
		if err != nil {
			t.Fatalf("LoadAppImageDescriptor(%s): %v", app, err)
		}
		if appImage.SourceDir != "packaging/apps/"+app {
			t.Errorf("%s sourceDir = %s", app, appImage.SourceDir)
		}
		if len(appImage.BinaryTargets) == 0 {
			t.Errorf("%s has no binaryTargets", app)
		}
	}
	if _, err := descriptor.LoadAppImageDescriptor(repo, fontApp); err == nil || !strings.Contains(err.Error(), "is a font app") {
		t.Errorf("font appimage error = %v", err)
	}
	if _, err := descriptor.LoadDescriptor(repo, "nope"); err == nil || !strings.Contains(err.Error(), "Unknown app") {
		t.Errorf("unknown app error = %v", err)
	}
	if _, err := descriptor.LoadDescriptor(repo, "../etc"); err == nil || !strings.Contains(err.Error(), "Invalid app name") {
		t.Errorf("bad name error = %v", err)
	}
	if descriptor.ResolveApp(repo, "nope") != nil {
		t.Error("ResolveApp(nope) should be nil")
	}
}

func rawDoc(t *testing.T, repo repo.Repo, app, root string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(repo.DescriptorPath(app, root))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func clone(value map[string]any) map[string]any {
	data, _ := json.Marshal(value)
	var copyValue map[string]any
	_ = json.Unmarshal(data, &copyValue)
	return copyValue
}

func nested(m map[string]any, key string) map[string]any {
	return m[key].(map[string]any)
}

func expectErr(t *testing.T, raw any, app, root, want string) {
	t.Helper()
	_, err := descriptor.ValidateDescriptor(raw, app, root)
	if err == nil {
		t.Errorf("expected error containing %q, got nil", want)
		return
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want contains %q", err.Error(), want)
	}
}

func expectValid(t *testing.T, raw any, app, root string) descriptor.Descriptor {
	t.Helper()
	got, err := descriptor.ValidateDescriptor(raw, app, root)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return got
}

func TestNegativeAppImageValidation(t *testing.T) {
	repo := testRepo(t)
	base := rawDoc(t, repo, "vscode", "apps")
	cases := []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{"id mismatch", func(c map[string]any) { c["id"] = "code" }, "does not match directory"},
		{"missing appName", func(c map[string]any) { delete(c, "appName") }, "appName: Invalid input: expected string, received undefined"},
		{"sourceDir absolute", func(c map[string]any) { c["sourceDir"] = "/etc" }, "must be a repository-relative path"},
		{"sourceDir parent", func(c map[string]any) { c["sourceDir"] = "../../etc" }, "must be a repository-relative path"},
		{"sourceDir dot segment", func(c map[string]any) { c["sourceDir"] = "./packaging/apps/vscode" }, "must be a repository-relative path"},
		{"sourceDir empty segment", func(c map[string]any) { c["sourceDir"] = "packaging//apps/vscode" }, "must be a repository-relative path"},
		{"buildCommand arbitrary shell", func(c map[string]any) { c["buildCommand"] = "bash -c evil" }, "buildCommand must be ./build.sh"},
		{"binaryTargets empty", func(c map[string]any) { c["binaryTargets"] = []any{} }, "binaryTargets: Too small"},
		{"tagPrefix invalid", func(c map[string]any) { c["tagPrefix"] = "bad prefix" }, "tagPrefix: must be a safe reference"},
		{"assetPrefix mismatch", func(c map[string]any) { c["assetPrefix"] = "code" }, "assetPrefix (code) must equal cask (vscode)"},
		{"cask mismatch", func(c map[string]any) { c["cask"] = "other-cask"; c["assetPrefix"] = "other-cask" }, "id (vscode) must equal cask (other-cask)"},
		{"unknown artifact kind", func(c map[string]any) { nested(c, "artifact")["kind"] = "ftp" }, "Unknown artifact kind: ftp"},
		{"unknown payload kind", func(c map[string]any) { nested(c, "payload")["kind"] = "tar" }, "Unknown payload kind: tar"},
		{"advisory alias", func(c map[string]any) { c["advisory"] = c["artifact"] }, "advisory is not a known field"},
		{"removed smoke block", func(c map[string]any) { c["smoke"] = map[string]any{"ignoreDefunct": []any{"sh"}} }, "smoke is not a known field"},
		{"unknown top key", func(c map[string]any) { c["totallyUnknown"] = true }, "totallyUnknown is not a known field"},
		{"unknown nested key", func(c map[string]any) {
			nested(c, "updater")["patchEndpoit"] = map[string]any{"from": "a", "textReplacement": "b", "binaryReplacement": "c", "targets": "all"}
		}, "patchEndpoit is not a known field"},
		{"json asset http", func(c map[string]any) { nested(c, "artifact")["url"] = "http://update.example/json" }, "must be https"},
		{"bad dotted field", func(c map[string]any) { nested(c, "artifact")["sha256Field"] = "not a field" }, "must be a dotted field path"},
		{"icon size", func(c map[string]any) { nested(c, "icon")["size"] = "big" }, "icon.size: must be a WxH size or scalable"},
		{"icon base", func(c map[string]any) { nested(c, "icon")["base"] = "remote" }, "icon.base: Invalid option"},
		{"architectures empty", func(c map[string]any) { c["architectures"] = []any{} }, "architectures: Too small"},
		{"architectures invalid", func(c map[string]any) { c["architectures"] = []any{"riscv"} }, "architectures.0: Invalid option"},
		{"architectures dup", func(c map[string]any) { c["architectures"] = []any{"amd64", "amd64"} }, "architectures[1] duplicates"},
		{"patch length mismatch", func(c map[string]any) {
			nested(c, "updater")["patchEndpoint"] = map[string]any{
				"from": "update.code.visualstudio.com", "textReplacement": "update.invalid",
				"binaryReplacement": "short", "targets": "all",
			}
		}, "patch length mismatch"},
		{"updater env key", func(c map[string]any) { nested(c, "updater")["env"] = map[string]any{"bad key": "1"} }, "not a valid name"},
		{"updater env newline", func(c map[string]any) { nested(c, "updater")["env"] = map[string]any{"OK": "value\ninjected"} }, "newlines or NUL"},
		{"residual patterns empty", func(c map[string]any) {
			nested(c, "updater")["residualScan"] = map[string]any{"patterns": []any{}, "severity": "error"}
		}, "patterns: Too small"},
		{"residual severity", func(c map[string]any) {
			nested(c, "updater")["residualScan"] = map[string]any{"patterns": []any{"x"}, "severity": "loud"}
		}, "severity: Invalid option"},
		{"watch feedUrl missing", func(c map[string]any) { delete(nested(c, "watch"), "feedUrl") }, "watch.feedUrl: Invalid input: expected string"},
		{"watch format missing", func(c map[string]any) { delete(nested(c, "watch"), "format") }, "watch.format: Invalid option"},
		{"watch versionPattern invalid", func(c map[string]any) { nested(c, "watch")["versionPattern"] = "(" }, "watch.versionPattern must be a valid regular expression"},
		{"watch string", func(c map[string]any) { c["watch"] = "https://example.com/releases.atom" }, "watch: Invalid input: expected object"},
		{"wayland backend invalid", func(c map[string]any) { c["waylandBackend"] = "gtk" }, "waylandBackend: Invalid option"},
		{"wayland opt out backend", func(c map[string]any) { c["waylandOnly"] = false; c["waylandBackend"] = "gdk" }, "waylandBackend is set on an app that opts out of the rule"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copyValue := clone(base)
			tc.mutate(copyValue)
			expectErr(t, copyValue, "vscode", "apps", tc.want)
		})
	}
}

func TestDescriptorSchemaMakesDefaultsOptional(t *testing.T) {
	data, err := json.Marshal(descriptor.DescriptorJSONSchema())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	branches := doc["oneOf"].([]any)
	if len(branches) != 2 {
		t.Fatalf("branches = %d, want 2", len(branches))
	}
	checkOptional := func(branch any, field string) {
		t.Helper()
		required := map[string]bool{}
		for _, value := range branch.(map[string]any)["required"].([]any) {
			required[value.(string)] = true
		}
		if required[field] {
			t.Errorf("schema requires %q even though the loader defaults it", field)
		}
	}
	checkOptional(branches[0], "kind")
	checkOptional(branches[0], "waylandOnly")
	checkOptional(branches[1], "channel")
}

func TestSpecificAppValidation(t *testing.T) {
	repo := testRepo(t)
	cases := []struct {
		app    string
		mutate func(map[string]any)
		want   string
	}{
		{"opencode-desktop", func(c map[string]any) { nested(c, "artifact")["downloadHosts"] = []any{} }, "downloadHosts: Too small"},
		{"opencode-desktop", func(c map[string]any) { delete(nested(c, "artifact"), "assetTemplate") }, "artifact.assetTemplate: Invalid input: expected string"},
		{"opencode-desktop", func(c map[string]any) { nested(c, "artifact")["assetTemplate"] = "opencode.desb" }, "must contain {arch}"},
		{"opencode-desktop", func(c map[string]any) { nested(c, "artifact")["downloadHosts"] = "opencode.ai" }, "downloadHosts: Invalid input: expected array"},
		{"little-genius", func(c map[string]any) { nested(nested(c, "updater"), "patchEndpoint")["targets"] = []any{} }, "targets: Too small"},
		{"little-genius", func(c map[string]any) {
			nested(nested(c, "updater"), "patchEndpoint")["targets"] = []any{"../../etc/hosts"}
		}, "repository-relative"},
		{"little-genius", func(c map[string]any) { nested(c, "artifact")["kind"] = "update-manifest" }, "must contain {arch}"},
		{"wfhelper", func(c map[string]any) {
			nested(c, "payload")["rename"] = map[string]any{"WFHelper.AppImage": "../../evil"}
		}, "repository-relative"},
		{"wfhelper", func(c map[string]any) { delete(nested(c, "artifact"), "tagPrefix") }, "artifact.tagPrefix: Invalid input: expected string, received undefined"},
		{"wfhelper", func(c map[string]any) { nested(c, "artifact")["assetPrefix"] = "x" }, "artifact.assetPrefix is not a known field"},
		{"wfhelper", func(c map[string]any) { nested(c, "artifact")["assetNameTemplate"] = "no-version-here.deb" }, "must contain a placeholder"},
		{"wfhelper", func(c map[string]any) { nested(c, "artifact")["assetNameTemplate"] = "app-{bogus}.deb" }, "unknown placeholder"},
		{"vscode", func(c map[string]any) {
			c["quickSharun"] = map[string]any{"libraries": []any{"/usr/lib\ninjected"}}
		}, "must be a single line"},
		{"vscode", func(c map[string]any) {
			c["quickSharun"] = map[string]any{"targets": []any{"./bin/code-tunnel"}}
		}, "must be a repository-relative path"},
		{"little-genius", func(c map[string]any) {
			nested(c, "payload")["trees"] = []any{map[string]any{"source": "usr/lib", "target": "./bin"}}
		}, "must be a repository-relative path"},
		{"little-genius", func(c map[string]any) {
			files := nested(c, "payload")["files"].([]any)
			nested(c, "payload")["files"] = append(files, "usr/local/bin/little-genius")
		}, "duplicate basename"},
		{"vscode", func(c map[string]any) {
			c["payload"] = map[string]any{"kind": "font-files", "files": []any{"font.ttf"}}
		}, "must not be font-files"},
		{"firefox", func(c map[string]any) { nested(c, "artifact")["urlTemplate"] = "https://ftp.mozilla.org/fixed.tar.xz" }, "urlTemplate must contain {version}"},
		{"firefox", func(c map[string]any) { nested(c, "artifact")["signatureTemplate"] = "signature.asc" }, "signatureTemplate must contain {url}"},
		{"firefox", func(c map[string]any) { nested(c, "artifact")["fingerprint"] = "nope" }, "fingerprint"},
		{"firefox", func(c map[string]any) {
			nested(c, "artifact")["urlTemplate"] = "https://ftp.mozilla.org/{version}/firefox-{version}-{bogus}.tar.xz"
		}, "unknown placeholder"},
		{"opencode-desktop", func(c map[string]any) {
			nested(c, "artifact")["assetTemplate"] = "opencode-desktop-linux-{arch}-{bogus}.deb"
		}, "unknown placeholder"},
		{"little-genius", func(c map[string]any) {
			nested(c, "artifact")["assetTemplate"] = "linux_x86_64_deb-{bogus}"
		}, "unknown placeholder"},
		{"gitcomet", func(c map[string]any) { nested(c, "watch")["versionPattern"] = "^v\\d+\\.\\d+" }, "must contain a capture group"},
		{"firefox", func(c map[string]any) { nested(c, "artifact")["keyPath"] = "../../etc/key" }, "repository-relative path"},
		{"gitcomet", func(c map[string]any) { nested(c, "watch")["skipPattern"] = "[" }, "watch.skipPattern must be a valid regular expression"},
		{"gitcomet", func(c map[string]any) { nested(c, "watch")["skipPattern"] = "" }, "watch.skipPattern: Too small"},
		{"vscode", func(c map[string]any) { nested(c, "artifact")["kind"] = "apt" }, "Unknown artifact kind: apt"},
	}
	for _, tc := range cases {
		base := rawDoc(t, repo, tc.app, "apps")
		copyValue := clone(base)
		tc.mutate(copyValue)
		expectErr(t, copyValue, tc.app, "apps", tc.want)
	}
}

func TestWatchVariants(t *testing.T) {
	repo := testRepo(t)
	base := rawDoc(t, repo, "vscode", "apps")
	valid := []struct {
		name  string
		watch any
	}{
		{"atom minimal", map[string]any{"feedUrl": "https://example.com/releases.atom", "format": "atom", "versionPattern": "^(\\d+)$"}},
		{"github release", map[string]any{"feedUrl": "https://api.github.com/repos/acme/app/releases/latest", "format": "github-release", "versionPattern": "^(\\d+)$"}},
		{"github release slash", map[string]any{"feedUrl": "https://api.github.com/repos/acme/app/releases/latest/", "format": "github-release", "versionPattern": "^(\\d+)$"}},
		{"json tag", map[string]any{"feedUrl": "https://api.github.com/repos/acme/app/releases/latest", "format": "json", "versionField": "tag_name", "versionPattern": "^(\\d+)$"}},
		{"json plain", map[string]any{"feedUrl": "https://api.avakot.org/lg/manifest.json", "format": "json", "versionField": "version", "versionPattern": "^(\\d+)$"}},
	}
	for _, tc := range valid {
		copyValue := clone(base)
		copyValue["watch"] = tc.watch
		expectValid(t, copyValue, "vscode", "apps")
	}
	invalid := []struct {
		name  string
		watch map[string]any
		want  string
	}{
		{"github release bad host", map[string]any{"feedUrl": "https://github.com/acme/app/releases.atom", "format": "github-release", "versionPattern": "^(\\d+)$"}, "must be a GitHub latest-release URL"},
		{"github release list endpoint", map[string]any{"feedUrl": "https://api.github.com/repos/acme/app/releases", "format": "github-release", "versionPattern": "^(\\d+)$"}, "must be a GitHub latest-release URL"},
		{"json tag field bad", map[string]any{"feedUrl": "https://api.github.com/repos/acme/app/releases/latest", "format": "json", "versionField": "id", "versionPattern": "^(\\d+)$"}, "versionField must be tag_name or name"},
		{"json repo mismatch", map[string]any{"feedUrl": "https://api.github.com/repos/acme/app/releases/latest", "format": "json", "versionField": "tag_name", "repo": "other/app", "versionPattern": "^(\\d+)$"}, "does not match watch.repo"},
		{"json missing versionField", map[string]any{"feedUrl": "https://api.avakot.org/lg/manifest.json", "format": "json", "versionPattern": "^(\\d+)$"}, "versionField is required when format is \"json\""},
		{"bad format", map[string]any{"feedUrl": "https://example.com/x", "format": "rss", "versionPattern": "^(\\d+)$"}, "watch.format: Invalid option"},
		{"atom versionField", map[string]any{"feedUrl": "https://example.com/releases.atom", "format": "atom", "versionPattern": "^(\\d+)$", "versionField": "version"}, "versionField requires format \"json\""},
		{"bad dotted", map[string]any{"feedUrl": "https://api.avakot.org/lg/manifest.json", "format": "json", "versionField": "a..b", "versionPattern": "^(\\d+)$"}, "must be a dotted field path"},
	}
	for _, tc := range invalid {
		copyValue := clone(base)
		copyValue["watch"] = tc.watch
		expectErr(t, copyValue, "vscode", "apps", tc.want)
	}
}

func TestFontValidation(t *testing.T) {
	repo := testRepo(t)
	base := rawDoc(t, repo, fontApp, "fonts")
	// Defaults and channel.
	noChannel := clone(base)
	delete(noChannel, "channel")
	loaded := expectValid(t, noChannel, fontApp, "fonts")
	font := loaded.(*descriptor.FontDescriptor)
	if font.Channel != "stable" {
		t.Errorf("channel default = %q", font.Channel)
	}
	valid := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"fixed asset", func(c map[string]any) { nested(c, "artifact")["assetNameTemplate"] = "MapleMono-static.zip" }},
	}
	for _, tc := range valid {
		copyValue := clone(base)
		tc.mutate(copyValue)
		expectValid(t, copyValue, fontApp, "fonts")
	}
	invalid := []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{"appimage field buildCommand", func(c map[string]any) { c["buildCommand"] = "./build.sh" }, "buildCommand is not a known field"},
		{"appimage field icon", func(c map[string]any) { c["icon"] = map[string]any{"source": "a.png", "size": "512x512"} }, "icon is not a known field"},
		{"payload kind", func(c map[string]any) { nested(c, "payload")["kind"] = "deb-tree" }, "Unknown payload kind: deb-tree"},
		{"artifact kind", func(c map[string]any) { nested(c, "artifact")["kind"] = "avakot" }, "Unknown artifact kind: avakot"},
		{"non zip", func(c map[string]any) { nested(c, "artifact")["assetNameTemplate"] = "fonts.tar.gz" }, "must be a .zip archive"},
		{"arch token", func(c map[string]any) { nested(c, "artifact")["assetNameTemplate"] = "fonts-{arch}.zip" }, "must not name an architecture"},
		{"unknown token", func(c map[string]any) { nested(c, "artifact")["assetNameTemplate"] = "fonts-{bogus}.zip" }, "unknown placeholder"},
		{"empty tagPrefix", func(c map[string]any) { nested(c, "artifact")["tagPrefix"] = "" }, "fonts/" + fontApp + "/app.json.artifact.tagPrefix"},
		{"not font file", func(c map[string]any) {
			files := nested(c, "payload")["files"].([]any)
			nested(c, "payload")["files"] = append(files, "LICENSE.txt")
		}, "is not a font file: LICENSE.txt"},
		{"nested path", func(c map[string]any) {
			files := nested(c, "payload")["files"].([]any)
			nested(c, "payload")["files"] = append(files, "fonts/Otro.ttf")
		}, "payload.files."},
		{"duplicate file", func(c map[string]any) {
			files := nested(c, "payload")["files"].([]any)
			nested(c, "payload")["files"] = append(files, files[0])
		}, "duplicates"},
		{"empty files", func(c map[string]any) { nested(c, "payload")["files"] = []any{} }, "payload.files: Too small"},
		{"cask mismatch", func(c map[string]any) { c["cask"] = "other" }, "must equal cask"},
		{"bad channel", func(c map[string]any) { c["channel"] = "nightly" }, "channel: Invalid option"},
		{"wrong root", func(c map[string]any) {}, "declares kind \"font\", which belongs under packaging/fonts"},
	}
	for _, tc := range invalid {
		copyValue := clone(base)
		tc.mutate(copyValue)
		root := "fonts"
		if tc.name == "wrong root" {
			root = "apps"
		}
		expectErr(t, copyValue, fontApp, root, tc.want)
	}
	// An AppImage document read as a font is missing every build input.
	appImageDoc := rawDoc(t, repo, "vscode", "apps")
	expectErr(t, appImageDoc, "vscode", "fonts", "declares kind \"appimage\", which belongs under packaging/apps")
	// A font document claiming appimage kind fails the appimage shape.
	fontAsAppImage := clone(base)
	fontAsAppImage["kind"] = "appimage"
	expectErr(t, fontAsAppImage, fontApp, "fonts", "displayName")
}

func TestSchemaBranches(t *testing.T) {
	root := descriptor.DescriptorJSONSchema()
	raw, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Schema string `json:"$schema"`
		OneOf  []struct {
			Properties map[string]any `json:"properties"`
		} `json:"oneOf"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.OneOf) != 2 {
		t.Fatalf("branches = %d", len(parsed.OneOf))
	}
	appImageBranch := parsed.OneOf[0].Properties
	fontBranch := parsed.OneOf[1].Properties
	for _, key := range []string{"artifact", "payload", "id", "buildCommand"} {
		if appImageBranch[key] == nil {
			t.Errorf("appimage branch missing %s", key)
		}
	}
	for _, key := range []string{"artifact", "payload", "id", "homepage", "channel"} {
		if fontBranch[key] == nil {
			t.Errorf("font branch missing %s", key)
		}
	}
	if fontBranch["buildCommand"] != nil {
		t.Error("font branch has buildCommand")
	}
}

func TestDescriptorPreservesRecordOrder(t *testing.T) {
	repo := testRepo(t)
	loaded, err := descriptor.LoadDescriptor(repo, "firefox")
	if err != nil {
		t.Fatal(err)
	}
	app := loaded.(*descriptor.AppImageDescriptor)
	wantUpdater := []string{"MOZ_LEGACY_PROFILES", "MOZ_APP_LAUNCHER", "SHARUN_FALLBACK_LIBRARY_PATH"}
	if got := app.Updater.Env.Keys(); !reflect.DeepEqual(got, wantUpdater) {
		t.Errorf("updater env keys = %v, want %v", got, wantUpdater)
	}
	wantSharun := []string{"DEPLOY_OPENGL", "DEPLOY_VULKAN", "URUNTIME_PRELOAD", "CROSS_LIBC_DLOPEN"}
	if got := app.QuickSharun.Env.Keys(); !reflect.DeepEqual(got, wantSharun) {
		t.Errorf("quickSharun env keys = %v, want %v", got, wantSharun)
	}
}

func writeDescriptor(t *testing.T, root, app, dirRoot string, raw map[string]any) {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "packaging", dirRoot, app)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDescriptorRequiresContainedRegularFilesAndUniqueIDs(t *testing.T) {
	base := testRepo(t)
	raw := rawDoc(t, base, "zed", "apps")
	raw["desktopTemplate"] = "evil.desktop"

	root := t.TempDir()
	writeDescriptor(t, root, "zed", "apps", raw)
	appDir := filepath.Join(root, "packaging", "apps", "zed")
	outside := filepath.Join(t.TempDir(), "outside.desktop")
	if err := os.WriteFile(outside, []byte("[Desktop Entry]\nName=Evil\nExec=sh\nIcon=evil\nType=Application\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(appDir, "evil.desktop")); err != nil {
		t.Fatal(err)
	}
	if _, err := descriptor.LoadDescriptor(repo.Repo{Root: root}, "zed"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlinked desktop template error = %v", err)
	}

	dupRoot := t.TempDir()
	writeDescriptor(t, dupRoot, "zed", "apps", raw)
	writeDescriptor(t, dupRoot, "zed", "fonts", map[string]any{"kind": "font", "id": "zed"})
	if _, err := descriptor.LoadDescriptor(repo.Repo{Root: dupRoot}, "zed"); err == nil || !strings.Contains(err.Error(), "Duplicate app id") {
		t.Errorf("duplicate app id error = %v", err)
	}

	listRoot := t.TempDir()
	writeDescriptor(t, listRoot, "good-app", "apps", map[string]any{"id": "good-app"})
	writeDescriptor(t, listRoot, "Bad_Name", "apps", map[string]any{"id": "Bad_Name"})
	apps := descriptor.ListApps(repo.Repo{Root: listRoot}, "appimage")
	if len(apps) != 1 || apps[0] != "good-app" {
		t.Errorf("ListApps = %v, want [good-app]", apps)
	}
}
