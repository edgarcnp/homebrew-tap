package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

const waylandGuard = "#!/bin/sh\n" +
	"# guard\n" +
	"if [ -z \"${WAYLAND_DISPLAY:-}\" ] && [ -z \"${WAYLAND_SOCKET:-}\" ]\n" +
	"then\n" +
	"  printf '%s\\n' \"This AppImage needs a Wayland session.\" >&2\n" +
	"  printf '%s\\n' \"WAYLAND_DISPLAY is unset, so there is no compositor to draw on.\" >&2\n" +
	"  exit 1\n" +
	"fi\n"

func fixtureDescriptor(updater descriptor.UpdaterConfig, extra ...descriptor.ExtraFile) *descriptor.AppImageDescriptor {
	app := descriptorWith(updater)
	app.ID = "fixture"
	if len(extra) > 0 {
		app.ExtraFiles = extra
	}
	return app
}

func envMapFromJSON(text string) *descriptor.EnvMap {
	var env descriptor.EnvMap
	if err := env.UnmarshalJSON([]byte(text)); err != nil {
		panic(err)
	}
	return &env
}

func TestFinalizeWritesEnvOnceAndInstallsHook(t *testing.T) {
	appDir := t.TempDir()
	appsDir := t.TempDir()
	writeTestFile(t, appDir, "bin/app", []byte("binary"))
	writeTestFile(t, appsDir, "fixture/templates/prevent-autoupdate.hook", []byte("#!/bin/sh\n"))
	app := fixtureDescriptor(descriptor.UpdaterConfig{
		Env:  envMapFromJSON("{\"CC_DISABLE_AUTO_UPDATE\":\"1\"}"),
		Hook: "templates/prevent-autoupdate.hook",
	})
	first, err := FinalizeApp(app, appDir, appsDir, filepath.Join(appDir, "absent-hook"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := FinalizeApp(app, appDir, appsDir, filepath.Join(appDir, "absent-hook"))
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || len(second) != 2 {
		t.Errorf("notes = %v / %v, want 2 each", first, second)
	}
	if got := string(readTestFile(t, appDir, ".env")); got != "CC_DISABLE_AUTO_UPDATE=1\n" {
		t.Errorf(".env = %q", got)
	}
	hookInfo, err := os.Stat(filepath.Join(appDir, "bin/prevent-autoupdate.hook"))
	if err != nil {
		t.Fatal(err)
	}
	if hookInfo.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("hook mode = %o, want executable", hookInfo.Mode().Perm())
	}
}

func TestFinalizeInstallsWaylandHookAndBackends(t *testing.T) {
	cases := []struct {
		backend string
		exports []string
	}{
		{"", nil},
		{"auto", nil},
		{"gdk", []string{"export GDK_BACKEND=wayland"}},
		{"electron", []string{"export XDG_SESSION_TYPE=wayland", "export ELECTRON_OZONE_PLATFORM_HINT=wayland"}},
		{"moz", []string{"export GDK_BACKEND=wayland", "export MOZ_ENABLE_WAYLAND=1"}},
	}
	for _, tc := range cases {
		t.Run("backend="+tc.backend, func(t *testing.T) {
			appDir := t.TempDir()
			appsDir := t.TempDir()
			hookSource := filepath.Join(appDir, "wayland-only.hook")
			if err := os.WriteFile(hookSource, []byte(waylandGuard), 0o644); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, appDir, "bin/app", []byte("binary"))
			app := fixtureDescriptor(descriptor.UpdaterConfig{})
			app.WaylandOnly = true
			app.WaylandBackend = tc.backend
			notes, err := FinalizeApp(app, appDir, appsDir, hookSource)
			if err != nil {
				t.Fatal(err)
			}
			if len(notes) != 1 || !strings.Contains(strings.Join(notes, "\n"), "Wayland-only hook") {
				t.Errorf("notes = %v", notes)
			}
			installed := filepath.Join(appDir, "bin", WaylandHookName)
			info, err := os.Stat(installed)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm()&0o111 != 0o111 {
				t.Errorf("hook mode = %o, want executable", info.Mode().Perm())
			}
			data, err := os.ReadFile(installed)
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			exports := []string{}
			for _, line := range strings.Split(content, "\n") {
				if strings.HasPrefix(line, "export ") {
					exports = append(exports, line)
				}
			}
			if strings.Join(exports, "|") != strings.Join(tc.exports, "|") {
				t.Errorf("exports = %v, want %v", exports, tc.exports)
			}
			if len(tc.exports) > 0 {
				guardIndex := strings.Index(content, "WAYLAND_DISPLAY is unset")
				exportIndex := strings.Index(content, "export ")
				if guardIndex < 0 || exportIndex < 0 || guardIndex > exportIndex {
					t.Errorf("guard must precede exports:\n%s", content)
				}
			}
		})
	}
}

func TestFinalizeHookExecution(t *testing.T) {
	appDir := t.TempDir()
	appsDir := t.TempDir()
	hookSource := filepath.Join(appDir, "wayland-only.hook")
	if err := os.WriteFile(hookSource, []byte(waylandGuard), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, appDir, "bin/app", []byte("binary"))
	app := fixtureDescriptor(descriptor.UpdaterConfig{})
	app.WaylandOnly = true
	if _, err := FinalizeApp(app, appDir, appsDir, hookSource); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(appDir, "bin", WaylandHookName)
	run := func(env []string, command string) *exec.Cmd {
		cmd := exec.Command("sh", "-c", command, "sh", hook)
		cmd.Env = env
		return cmd
	}
	baseEnv := []string{"PATH=" + os.Getenv("PATH")}
	refused := run(append(baseEnv, "DISPLAY=:1"), ". \"$1\"")
	output, err := refused.CombinedOutput()
	if err == nil || refused.ProcessState.ExitCode() != 1 {
		t.Fatalf("refusal = (%v, %q)", err, output)
	}
	if !strings.Contains(string(output), "needs a Wayland session") || !strings.Contains(string(output), "WAYLAND_DISPLAY is unset") {
		t.Errorf("refusal output = %q", output)
	}
	accepted := run(append(baseEnv, "WAYLAND_SOCKET=3"), ". \"$1\"")
	if output, err := accepted.CombinedOutput(); err != nil {
		t.Fatalf("WAYLAND_SOCKET accepted = (%v, %q)", err, output)
	}
}

func TestFinalizeReplacesSymlinkAtHookPath(t *testing.T) {
	appDir := t.TempDir()
	appsDir := t.TempDir()
	hookSource := filepath.Join(appDir, "wayland-only.hook")
	if err := os.WriteFile(hookSource, []byte(waylandGuard), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, appDir, "bin/app", []byte("binary"))
	writeTestFile(t, appDir, "bin/payload-file", []byte("payload bytes\n"))
	if err := os.Symlink(filepath.Join(appDir, "bin/payload-file"), filepath.Join(appDir, "bin", WaylandHookName)); err != nil {
		t.Fatal(err)
	}
	app := fixtureDescriptor(descriptor.UpdaterConfig{})
	app.WaylandOnly = true
	if _, err := FinalizeApp(app, appDir, appsDir, hookSource); err != nil {
		t.Fatal(err)
	}
	if got := string(readTestFile(t, appDir, "bin/payload-file")); got != "payload bytes\n" {
		t.Errorf("payload file = %q", got)
	}
	info, err := os.Lstat(filepath.Join(appDir, "bin", WaylandHookName))
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Errorf("hook is not a regular file: %v", info.Mode())
	}
}

func TestFinalizeOptOutAndMissingInputs(t *testing.T) {
	appDir := t.TempDir()
	appsDir := t.TempDir()
	writeTestFile(t, appDir, "bin/app", []byte("binary"))
	notes, err := FinalizeApp(fixtureDescriptor(descriptor.UpdaterConfig{}), appDir, appsDir, filepath.Join(appDir, "absent"))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Errorf("opt-out notes = %v, want empty", notes)
	}
	if _, err := os.Stat(filepath.Join(appDir, "bin", WaylandHookName)); !os.IsNotExist(err) {
		t.Errorf("opt-out installed a hook")
	}
	_, err = FinalizeApp(fixtureDescriptor(descriptor.UpdaterConfig{Hook: "templates/absent.hook"}), appDir, appsDir, filepath.Join(appDir, "absent"))
	if err == nil || !strings.Contains(err.Error(), "Missing runtime hook") {
		t.Errorf("missing hook error = %v", err)
	}
	app := fixtureDescriptor(descriptor.UpdaterConfig{})
	app.WaylandOnly = true
	_, err = FinalizeApp(app, appDir, appsDir, filepath.Join(appDir, "absent"))
	if err == nil || !strings.Contains(err.Error(), "Missing Wayland-only hook") {
		t.Errorf("missing wayland hook error = %v", err)
	}
	writeTestFile(t, appsDir, "fixture/templates/hook", []byte("#!/bin/sh\n"))
	noBin := t.TempDir()
	_, err = FinalizeApp(fixtureDescriptor(descriptor.UpdaterConfig{Hook: "templates/hook"}), noBin, appsDir, "")
	if err == nil || !strings.Contains(err.Error(), "Missing AppDir bin directory") {
		t.Errorf("missing bin error = %v", err)
	}
}

func TestFinalizeExtraFiles(t *testing.T) {
	appDir := t.TempDir()
	appsDir := t.TempDir()
	writeTestFile(t, appsDir, "fixture/templates/vaapi-defaults.js", []byte("pref(\"a\", true);\n"))
	app := fixtureDescriptor(descriptor.UpdaterConfig{}, descriptor.ExtraFile{
		Source: "templates/vaapi-defaults.js",
		Target: "bin/defaults/pref/vaapi-defaults.js",
	})
	first, err := FinalizeApp(app, appDir, appsDir, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := FinalizeApp(app, appDir, appsDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || len(second) != 1 {
		t.Errorf("notes = %v / %v", first, second)
	}
	installed := filepath.Join(appDir, "bin/defaults/pref/vaapi-defaults.js")
	data, err := os.ReadFile(installed)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pref(\"a\", true);\n" {
		t.Errorf("extra file = %q", data)
	}
	info, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("extra file mode = %o, want 644", info.Mode().Perm())
	}

	_, err = FinalizeApp(fixtureDescriptor(descriptor.UpdaterConfig{}, descriptor.ExtraFile{
		Source: "templates/absent.js",
		Target: "bin/prefs.js",
	}), appDir, appsDir, "")
	if err == nil || !strings.Contains(err.Error(), "Missing extra file") {
		t.Errorf("missing extra file error = %v", err)
	}

	writeTestFile(t, appDir, "bin/defaults/pref/channel-prefs.js", []byte("payload\n"))
	writeTestFile(t, appsDir, "fixture/templates/other.js", []byte("different\n"))
	_, err = FinalizeApp(fixtureDescriptor(descriptor.UpdaterConfig{}, descriptor.ExtraFile{
		Source: "templates/other.js",
		Target: "bin/defaults/pref/channel-prefs.js",
	}), appDir, appsDir, "")
	if err == nil || !strings.Contains(err.Error(), "Refusing to overwrite existing file") {
		t.Errorf("overwrite error = %v", err)
	}
}
