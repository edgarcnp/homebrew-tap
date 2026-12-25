package cask_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func testRepo(t *testing.T) repo.Repo {
	t.Helper()
	return repo.Repo{Root: testutil.RepoRoot(t)}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	return testutil.ContractFixture(t, name)
}

func TestReadEveryRealCask(t *testing.T) {
	repo := testRepo(t)
	for _, app := range descriptor.ListApps(repo, "appimage") {
		d, err := descriptor.LoadAppImageDescriptor(repo, app)
		if err != nil {
			t.Fatal(err)
		}
		state, err := cask.ReadCaskFile(repo.CaskPath(d.Cask))
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		if state.Kind != "appimage" {
			t.Errorf("%s kind = %s", app, state.Kind)
		}
		for _, architecture := range d.Architectures {
			if len(state.SHA256[arch.Architecture(architecture)]) != 64 {
				t.Errorf("%s %s sha256 = %q", app, architecture, state.SHA256[arch.Architecture(architecture)])
			}
		}
	}
	single, err := descriptor.LoadAppImageDescriptor(repo, "opencode-desktop")
	if err != nil {
		t.Fatal(err)
	}
	state, err := cask.ReadCaskFile(repo.CaskPath(single.Cask))
	if err != nil {
		t.Fatal(err)
	}
	if len(state.SHA256[arch.Amd64]) != 64 || state.SHA256[arch.Arm64] != "" {
		t.Errorf("single arch state = %+v", state)
	}
}

func TestReadCaskValidation(t *testing.T) {
	halfDual := "  version \"1.0.0\"\n  sha256 arm64_linux:  \"" + hashA + "\""
	if _, err := cask.ReadCask(halfDual); err == nil || !strings.Contains(err.Error(), "must pin either both arch checksums") {
		t.Errorf("half dual error = %v", err)
	}
	single := "  version \"1.0.0\"\n  sha256 \"" + hashA + "\"\n  depends_on arch: :x86_64\n  url \"https://example.com/app-1.0.0-x86_64.AppImage\"\n"
	parsed, err := cask.ReadCask(single)
	if err != nil || parsed.Kind != "appimage" || parsed.SHA256[arch.Amd64] != hashA {
		t.Errorf("single = %+v, %v", parsed, err)
	}
	if _, err := cask.ReadCask(""); err == nil || !strings.Contains(err.Error(), "version stanza") {
		t.Errorf("empty error = %v", err)
	}
	if _, err := cask.ReadCask("  version \"1.0.0\"\n  version \"1.0.1\"\n"); err == nil || !strings.Contains(err.Error(), "exactly one version stanza") {
		t.Errorf("dup version error = %v", err)
	}
	if _, err := cask.ReadCask("  version \"1.0\nnext_key=injected\"\n  sha256 \"" + hashA + "\"\n"); err == nil || !strings.Contains(err.Error(), "must not contain newlines") {
		t.Errorf("newline version error = %v", err)
	}
	badURL := "  version \"1.0.0\"\n  sha256 \"" + hashA + "\"\n  depends_on arch: :x86_64\n  url \"https://example.com/app-1.0.0-aarch64.AppImage\"\n"
	if _, err := cask.ReadCask(badURL); err == nil || !strings.Contains(err.Error(), "does not contain -x86_64.AppImage") {
		t.Errorf("bad url error = %v", err)
	}
	badURLWithAsset := "  version \"1.0.0\"\n  sha256 \"" + hashA + "\"\n  depends_on arch: :x86_64\n  url \"https://example.com/app-1.0.0-aarch64.AppImage\"\n  app_image \"app-1.0.0-x86_64.AppImage\"\n"
	if _, err := cask.ReadCask(badURLWithAsset); err == nil || !strings.Contains(err.Error(), "does not contain -x86_64.AppImage") {
		t.Errorf("bad url with app_image error = %v", err)
	}
	missingArch := "  version \"1.0.0\"\n  sha256 \"" + hashA + "\"\n  app_image \"app-1.0.0-x86_64.AppImage\"\n"
	if _, err := cask.ReadCask(missingArch); err == nil || !strings.Contains(err.Error(), "must contain exactly one depends_on arch") {
		t.Errorf("missing arch error = %v", err)
	}
	font := "  version \"1.0.0\"\n  sha256 \"" + hashA + "\"\n  font \"Demo-Regular.ttf\"\n"
	if parsed, err := cask.ReadCask(font); err != nil || parsed.Kind != "font" || parsed.FontSHA256 != hashA {
		t.Errorf("font = %+v, %v", parsed, err)
	}
}

func TestUpdateCask(t *testing.T) {
	source := strings.Join([]string{
		"cask \"demo\" do",
		"  version \"1.0.0\"",
		"  sha256 arm64_linux:  \"" + hashA + "\",",
		"         x86_64_linux: \"" + hashB + "\"",
		"end",
		"",
	}, "\n")
	updated, err := cask.UpdateCask(source, cask.State{Kind: "appimage", Version: "1.2.3", SHA256: map[arch.Architecture]string{arch.Amd64: strings.Repeat("1", 64), arch.Arm64: strings.Repeat("2", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(updated, "\n") != strings.Count(source, "\n") {
		t.Errorf("line count changed")
	}
	for _, want := range []string{"  version \"1.2.3\"\n", "sha256 arm64_linux:  \"" + strings.Repeat("2", 64) + "\",", "x86_64_linux: \"" + strings.Repeat("1", 64) + "\"", "cask \"demo\" do", "end\n"} {
		if !strings.Contains(updated, want) {
			t.Errorf("updated missing %q:\n%s", want, updated)
		}
	}
	if _, err := cask.UpdateCask("  version \"1.0.0\"\n", cask.State{Kind: "appimage", Version: "2.0.0", SHA256: map[arch.Architecture]string{arch.Amd64: hashA, arch.Arm64: hashB}}); err == nil || !strings.Contains(err.Error(), "must pin either both arch checksums") {
		t.Errorf("half update error = %v", err)
	}
	if _, err := cask.UpdateCask(source, cask.State{Kind: "appimage", Version: "bad\"version", SHA256: map[arch.Architecture]string{arch.Amd64: hashA, arch.Arm64: hashB}}); err == nil || !strings.Contains(err.Error(), "Unsafe cask version") {
		t.Errorf("unsafe version error = %v", err)
	}
	if _, err := cask.UpdateCask(source, cask.State{Kind: "appimage", Version: "2.0.0", SHA256: map[arch.Architecture]string{arch.Amd64: "short", arch.Arm64: hashB}}); err == nil || !strings.Contains(err.Error(), "Invalid x86_64 sha256") {
		t.Errorf("bad hash error = %v", err)
	}
	if _, err := cask.UpdateCask(source, cask.State{Kind: "appimage", Version: "2.0.0", SHA256: map[arch.Architecture]string{arch.Amd64: hashA}}); err == nil || !strings.Contains(err.Error(), "requires both arm64 and amd64") {
		t.Errorf("missing arm error = %v", err)
	}
	single := strings.Join([]string{
		"cask \"solo\" do",
		"  version \"0.1.29\"",
		"  sha256 \"" + hashA + "\"",
		"  url \"https://example.com/solo-#{version}-x86_64.AppImage\"",
		"  depends_on arch: :x86_64",
		"end",
		"",
	}, "\n")
	updated, err = cask.UpdateCask(single, cask.State{Kind: "appimage", Version: "0.1.30", SHA256: map[arch.Architecture]string{arch.Amd64: hashB}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated, "  version \"0.1.30\"\n") || !strings.Contains(updated, "sha256 \""+hashB+"\"") {
		t.Errorf("single update:\n%s", updated)
	}
	if _, err := cask.UpdateCask(single, cask.State{Kind: "appimage", Version: "0.1.30", SHA256: map[arch.Architecture]string{arch.Arm64: hashB}}); err == nil || !strings.Contains(err.Error(), "requires the amd64 checksum") {
		t.Errorf("single wrong arch error = %v", err)
	}
	fontSource := strings.Join([]string{
		"cask \"font-demo\" do",
		"  version \"8.0-beta.4\"",
		"  sha256 \"" + hashA + "\"",
		"end",
		"",
	}, "\n")
	fontUpdated, err := cask.UpdateCask(fontSource, cask.State{Kind: "font", Version: "8.0", FontSHA256: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fontUpdated, "  version \"8.0\"\n") || !strings.Contains(fontUpdated, "sha256 \""+strings.Repeat("d", 64)+"\"") {
		t.Errorf("font update:\n%s", fontUpdated)
	}
	archPinned := "  version \"1.0.0\"\n  sha256 arm64_linux: \"" + hashA + "\",\n"
	if _, err := cask.UpdateCask(archPinned, cask.State{Kind: "font", Version: "2.0", FontSHA256: hashA}); err == nil || !strings.Contains(err.Error(), "font cask update requires exactly one sha256") {
		t.Errorf("font on arch-pinned cask error = %v", err)
	}
	if _, err := cask.UpdateCask(source, cask.State{Kind: "mystery", Version: "2.0"}); err == nil || !strings.Contains(err.Error(), "Unknown cask kind") {
		t.Errorf("unknown kind error = %v", err)
	}
}

func TestWriteCaskAtomic(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "demo.rb")
	source := strings.Join([]string{
		"cask \"demo\" do",
		"  version \"1.0.0\"",
		"  sha256 arm64_linux:  \"" + hashA + "\",",
		"         x86_64_linux: \"" + hashB + "\"",
		"end",
		"",
	}, "\n")
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cask.WriteCask(file, cask.State{Kind: "appimage", Version: "9.9.9", SHA256: map[arch.Architecture]string{arch.Amd64: hashA, arch.Arm64: hashB}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), "version \"9.9.9\"") {
		t.Fatalf("written = %s, %v", data, err)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, %v", info.Mode().Perm(), err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("leftover temp files: %v", entries)
	}
}

func TestGoldenCaskExample(t *testing.T) {
	before := fixture(t, "cask-example-before.rb")
	state, err := cask.ReadCask(string(before))
	if err != nil {
		t.Fatal(err)
	}
	state.Version = "1.33.1"
	state.SHA256 = map[arch.Architecture]string{arch.Amd64: hashA}
	after, err := cask.UpdateCask(string(before), state)
	if err != nil {
		t.Fatal(err)
	}
	want := fixture(t, "cask-example-after.rb")
	if after != string(want) {
		t.Errorf("cask update mismatch:\n got: %s\nwant: %s", after, want)
	}
}

func TestCheckRealCasks(t *testing.T) {
	repo := testRepo(t)
	for _, app := range descriptor.ListApps(repo, "") {
		d, err := descriptor.LoadDescriptor(repo, app)
		if err != nil {
			t.Fatal(err)
		}
		caskToken := d.DescriptorCask()
		raw, err := os.ReadFile(repo.CaskPath(caskToken))
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		if problems := cask.CheckCask(d, string(raw)); len(problems) != 0 {
			t.Errorf("%s problems: %v", app, problems)
		}
	}
}

func TestCheckCaskDrift(t *testing.T) {
	repo := testRepo(t)
	opencode, err := descriptor.LoadAppImageDescriptor(repo, "opencode-desktop")
	if err != nil {
		t.Fatal(err)
	}
	singleSource, err := os.ReadFile(repo.CaskPath(opencode.Cask))
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(d *descriptor.AppImageDescriptor) descriptor.Descriptor {
		return d
	}
	commented := string(singleSource) + "\n  # arm64_linux: \"" + hashA + "\"\n"
	if problems := cask.CheckCask(wrap(opencode), commented); len(problems) != 0 {
		t.Errorf("commented problems = %v", problems)
	}
	mapped := string(singleSource) + "\n  arch intel: \"x86_64\"\n"
	if problems := cask.CheckCask(wrap(opencode), mapped); !strings.Contains(strings.Join(problems, "; "), "must not define an arch mapping") {
		t.Errorf("mapped problems = %v", problems)
	}

	vscode, err := descriptor.LoadAppImageDescriptor(repo, "vscode")
	if err != nil {
		t.Fatal(err)
	}
	sourceRaw, err := os.ReadFile(repo.CaskPath(vscode.Cask))
	if err != nil {
		t.Fatal(err)
	}
	source := string(sourceRaw)
	iconDrift := *vscode
	iconDrift.Icon = descriptor.IconConfig{Source: vscode.Icon.Source, Size: "999x999"}
	if problems := cask.CheckCask(wrap(&iconDrift), source); len(problems) != 2 || !strings.Contains(strings.Join(problems, "; "), "does not install the icon") {
		t.Errorf("icon drift = %v", problems)
	}
	urlDrift := *vscode
	urlDrift.SourceRepo = "someone/else"
	if problems := cask.CheckCask(wrap(&urlDrift), source); !strings.Contains(strings.Join(problems, "; "), "url does not match") {
		t.Errorf("url drift = %v", problems)
	}
	binaryDrift := *vscode
	binaryDrift.BinaryTargets = []string{"code-tunnel"}
	if problems := cask.CheckCask(wrap(&binaryDrift), source); !strings.Contains(strings.Join(problems, "; "), "missing binary target \"code-tunnel\"") {
		t.Errorf("binary drift = %v", problems)
	}
	tagDrift := *vscode
	tagDrift.TagPrefix = "other-v"
	if problems := cask.CheckCask(wrap(&tagDrift), source); !strings.Contains(strings.Join(problems, "; "), "livecheck does not match") {
		t.Errorf("tag drift = %v", problems)
	}
	broken := strings.Replace(source, "depends_on :linux", "depends_on :macos", 1)
	if problems := cask.CheckCask(wrap(vscode), broken); !strings.Contains(strings.Join(problems, "; "), "missing depends_on :linux") {
		t.Errorf("depends drift = %v", problems)
	}
	nameDrift := *vscode
	nameDrift.AppName = "Other Name"
	if problems := cask.CheckCask(wrap(&nameDrift), source); !strings.Contains(strings.Join(problems, "; "), "cask name does not match appName") {
		t.Errorf("name drift = %v", problems)
	}
	displayDrift := *vscode
	displayDrift.DisplayName = "Other Name"
	if problems := cask.CheckCask(wrap(&displayDrift), source); !strings.Contains(strings.Join(problems, "; "), "desktop entry Name does not match") {
		t.Errorf("display drift = %v", problems)
	}
	commentDrift := *vscode
	commentDrift.Comment = "Other comment"
	if problems := cask.CheckCask(wrap(&commentDrift), source); !strings.Contains(strings.Join(problems, "; "), "desktop entry Comment does not match") {
		t.Errorf("comment drift = %v", problems)
	}
	actionDrift := strings.Replace(source, "      Exec=\"{{HOMEBREW_PREFIX}}/bin/code\" --new-window %F\n", "      Exec=\"{{HOMEBREW_PREFIX}}/bin/code\" --new-window\n", 1)
	if actionDrift == source {
		t.Fatal("vscode action fixture did not contain the expected action line")
	}
	if problems := cask.CheckCask(wrap(vscode), actionDrift); !strings.Contains(strings.Join(problems, "; "), "desktop entry does not match the rendered template") {
		t.Errorf("action drift = %v", problems)
	}

	zed, err := descriptor.LoadAppImageDescriptor(repo, "zed")
	if err != nil {
		t.Fatal(err)
	}
	zedSourceRaw, err := os.ReadFile(repo.CaskPath(zed.Cask))
	if err != nil {
		t.Fatal(err)
	}
	zedSource := string(zedSourceRaw)
	if problems := cask.CheckCask(wrap(zed), zedSource); len(problems) != 0 {
		t.Errorf("zed problems = %v", problems)
	}
	unpatched := strings.Replace(zedSource, "^Exec=zed", "^Exec=other", 1)
	if problems := cask.CheckCask(wrap(zed), unpatched); !strings.Contains(strings.Join(problems, "; "), "does not rewrite Exec=zed") {
		t.Errorf("unpatched problems = %v", problems)
	}
	noCopy := strings.Replace(zedSource, "copy \"squashfs-root/share/applications/dev.zed.Zed.desktop\"", "copy \"squashfs-root/other.desktop\"", 1)
	if problems := cask.CheckCask(wrap(zed), noCopy); !strings.Contains(strings.Join(problems, "; "), "does not install") {
		t.Errorf("no copy problems = %v", problems)
	}
	borrowed := *opencode
	borrowed.CaskDesktopEntry = &descriptor.CaskDesktopEntry{From: "share/applications/dev.zed.Zed.desktop", Exec: "Exec=zed"}
	if problems := cask.CheckCask(wrap(&borrowed), string(singleSource)); !strings.Contains(strings.Join(problems, "; "), "does not read squashfs-root/share/applications") || !strings.Contains(strings.Join(problems, "; "), "must not also write a generated desktop entry") {
		t.Errorf("borrowed problems = %v", problems)
	}
	legacyIcon := strings.ReplaceAll(source, ".local/share/icons/hicolor/scalable/apps/vscode.svg", ".local/share/icons/hicolor/1024x1024/apps/vscode.png")
	if problems := cask.CheckCask(wrap(vscode), legacyIcon); !strings.Contains(strings.Join(problems, "; "), "scalable/apps/vscode.svg") {
		t.Errorf("svg problems = %v", problems)
	}
	withDesktopID := *vscode
	withDesktopID.DesktopID = "code-desktop"
	if problems := cask.CheckCask(wrap(&withDesktopID), source); strings.Contains(strings.Join(problems, "; "), "does not install the icon") {
		t.Errorf("desktopId changed the icon target: %v", problems)
	}
}

func TestExpectedURLsAndLauncher(t *testing.T) {
	repo := testRepo(t)
	zed, err := descriptor.LoadAppImageDescriptor(repo, "zed")
	if err != nil {
		t.Fatal(err)
	}
	if got := cask.ExpectedCaskURL(zed); got != "https://github.com/edgarcnp/homebrew-tap/releases/download/zed-v#{version}/zed-#{version}-x86_64.AppImage" {
		t.Errorf("zed url = %s", got)
	}
	if got := cask.ExpectedAppImageAsset(zed); got != "zed-#{version}-x86_64.AppImage" {
		t.Errorf("zed asset = %s", got)
	}
	dual := *zed
	dual.Architectures = []string{"amd64", "arm64"}
	if got := cask.ExpectedCaskURL(&dual); !strings.HasSuffix(got, "-#{arch}.AppImage") {
		t.Errorf("dual url = %s", got)
	}
	if got := cask.ExpectedAppImageAsset(&dual); got != "zed-#{version}-#{arch}.AppImage" {
		t.Errorf("dual asset = %s", got)
	}
	font, err := descriptor.LoadDescriptor(repo, "font-maple-mono-normal-nl-nf-mono")
	if err != nil {
		t.Fatal(err)
	}
	fontDesc := font.(*descriptor.FontDescriptor)
	wantURL := "https://github.com/" + strings.TrimPrefix(strings.TrimSuffix(fontDesc.Artifact.Repository, "/"), "https://api.github.com/repos/") + "/releases/download/" + fontDesc.Artifact.TagPrefix + "#{version}/" + strings.ReplaceAll(fontDesc.Artifact.AssetNameTemplate, "{version}", "#{version}")
	if got := cask.ExpectedFontURL(fontDesc); got != wantURL {
		t.Errorf("font url = %s, want %s", got, wantURL)
	}
	if cask.LauncherID(zed) != "zed" {
		t.Errorf("launcher = %s", cask.LauncherID(zed))
	}
	withDesktopID := *zed
	withDesktopID.DesktopID = "dev.zed.Zed"
	if cask.LauncherID(&withDesktopID) != "dev.zed.Zed" {
		t.Errorf("launcher desktopId = %s", cask.LauncherID(&withDesktopID))
	}
}

func TestFontCaskChecks(t *testing.T) {
	repo := testRepo(t)
	d, err := descriptor.LoadDescriptor(repo, "font-maple-mono-normal-nl-nf-mono")
	if err != nil {
		t.Fatal(err)
	}
	font, ok := d.(*descriptor.FontDescriptor)
	if !ok {
		t.Fatalf("font descriptor = %T", d)
	}
	raw, err := os.ReadFile(repo.CaskPath(font.Cask))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	check := func(desc *descriptor.FontDescriptor, src string) []string {
		return cask.CheckCask(desc, src)
	}
	if problems := check(font, source); len(problems) != 0 {
		t.Errorf("font problems = %v", problems)
	}
	withExtraFont := source + "\n  font \"Extra-Regular.ttf\"\n"
	if problems := check(font, withExtraFont); !strings.Contains(strings.Join(problems, "; "), "unexpected font stanza") {
		t.Errorf("extra font problems = %v", problems)
	}
	missing := strings.Replace(source, "  font \""+font.Payload.Files[0]+"\"", "", 1)
	if problems := check(font, missing); !strings.Contains(strings.Join(problems, "; "), "missing font stanza") {
		t.Errorf("missing stanza = %v", problems)
	}
	urlDrift := *font
	urlDrift.Homepage = "https://example.com/"
	if problems := check(&urlDrift, source); !strings.Contains(strings.Join(problems, "; "), "homepage does not match") {
		t.Errorf("homepage drift = %v", problems)
	}
	nameDrift := *font
	nameDrift.AppName = "Other"
	if problems := check(&nameDrift, source); !strings.Contains(strings.Join(problems, "; "), "cask name does not match appName") {
		t.Errorf("name drift = %v", problems)
	}
	archived := *font
	archived.Artifact.AssetNameTemplate = "Other.zip"
	if problems := check(&archived, source); !strings.Contains(strings.Join(problems, "; "), "url does not match") {
		t.Errorf("asset drift = %v", problems)
	}
	withImage := source + "\n  app_image \"x.AppImage\"\n"
	if problems := check(font, withImage); !strings.Contains(strings.Join(problems, "; "), "must not install an AppImage") {
		t.Errorf("image problems = %v", problems)
	}
	withPostflight := source + "\n  postflight_steps do\n  end\n"
	if problems := check(font, withPostflight); !strings.Contains(strings.Join(problems, "; "), "must not run postflight_steps") {
		t.Errorf("postflight problems = %v", problems)
	}
	withArch := source + "\n  depends_on arch: :x86_64\n"
	if problems := check(font, withArch); !strings.Contains(strings.Join(problems, "; "), "must not depend on an arch") {
		t.Errorf("arch problems = %v", problems)
	}
	stable := *font
	stable.Channel = "stable"
	problems := strings.Join(check(&stable, source), "; ")
	if !strings.Contains(problems, "stable cask must not carry the prerelease caveats") || !strings.Contains(problems, "stable cask must not skip livecheck") {
		t.Errorf("stable problems = %v", problems)
	}
	if font.Channel != "prerelease" {
		t.Errorf("expected fixture font prerelease, got %s", font.Channel)
	}
	stableCask := strings.Join([]string{
		"cask \"" + stable.Cask + "\" do",
		"  version \"1.0\"",
		"  sha256 \"" + hashA + "\"",
		"  url \"" + cask.ExpectedFontURL(&stable) + "\"",
		"  name \"" + stable.AppName + "\"",
		"  homepage \"" + stable.Homepage + "\"",
		"  livecheck do",
		"    url :homepage",
		"  end",
	}, "\n")
	for _, file := range stable.Payload.Files {
		stableCask += "\n  font \"" + file + "\""
	}
	stableCask += "\n  depends_on :linux\nend\n"
	if problems := check(&stable, stableCask); len(problems) != 0 {
		t.Errorf("stable cask problems = %v", problems)
	}
}

func TestStateJSON(t *testing.T) {
	appImage := cask.State{Kind: "appimage", Version: "1.0.0", SHA256: map[arch.Architecture]string{arch.Amd64: hashA, arch.Arm64: hashB}}
	got, err := appImage.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"kind\":\"appimage\",\"version\":\"1.0.0\",\"sha256\":{\"arm64\":\"" + hashB + "\",\"amd64\":\"" + hashA + "\"}}"
	if string(got) != want {
		t.Errorf("appimage json = %s, want %s", got, want)
	}
	font := cask.State{Kind: "font", Version: "8.0", FontSHA256: hashA}
	got, err = font.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want = "{\"kind\":\"font\",\"version\":\"8.0\",\"sha256\":\"" + hashA + "\"}"
	if string(got) != want {
		t.Errorf("font json = %s, want %s", got, want)
	}
}
