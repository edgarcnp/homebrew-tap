package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func pathIn(root, relative string) string { return filepath.Join(root, relative) }

func makeSharun(t *testing.T, appDir string) {
	t.Helper()
	writeTestFile(t, appDir, "sharun", []byte("#!/bin/sh\nexit 0\n"))
	if err := os.Chmod(pathIn(appDir, "sharun"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func wrapHardlink(t *testing.T, appDir, relative string) {
	t.Helper()
	full := pathIn(appDir, relative)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(pathIn(appDir, "sharun"), full); err != nil {
		t.Fatal(err)
	}
}

func writeExecutable(t *testing.T, appDir, relative, content string) {
	t.Helper()
	full := pathIn(appDir, relative)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(full, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileSharunSidecars(t *testing.T) {
	t.Run("electron sidecar", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/opencode-cli")
		wrapHardlink(t, appDir, "bin/resources/opencode-cli")
		writeExecutable(t, appDir, "shared/bin/opencode-cli", "#!/bin/sh\nexit 0\n")
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		sidecar := pathIn(appDir, "bin/resources/opencode-cli")
		target, err := os.Readlink(sidecar)
		if err != nil || target != "../opencode-cli" {
			t.Errorf("sidecar link = (%q, %v)", target, err)
		}
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if target, _ := os.Readlink(sidecar); target != "../opencode-cli" {
			t.Errorf("second run link = %q", target)
		}
	})
	t.Run("nesting depth", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/nested")
		wrapHardlink(t, appDir, "bin/resources/app/nested")
		writeExecutable(t, appDir, "shared/bin/nested", "#!/bin/sh\nexit 0\n")
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if target, _ := os.Readlink(pathIn(appDir, "bin/resources/app/nested")); target != "../../nested" {
			t.Errorf("nested link = %q", target)
		}
	})
	t.Run("lib helper", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/WebKitWebProcess")
		wrapHardlink(t, appDir, "lib/webkit2gtk-4.1/WebKitWebProcess")
		writeExecutable(t, appDir, "shared/bin/WebKitWebProcess", "#!/bin/sh\nexit 0\n")
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		link := pathIn(appDir, "lib/webkit2gtk-4.1/WebKitWebProcess")
		if target, _ := os.Readlink(link); target != "../../bin/WebKitWebProcess" {
			t.Errorf("lib link = %q", target)
		}
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if target, _ := os.Readlink(link); target != "../../bin/WebKitWebProcess" {
			t.Errorf("second lib link = %q", target)
		}
	})
	t.Run("lib nesting depth", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/helper")
		wrapHardlink(t, appDir, "lib/a/b/helper")
		writeExecutable(t, appDir, "shared/bin/helper", "#!/bin/sh\nexit 0\n")
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if target, _ := os.Readlink(pathIn(appDir, "lib/a/b/helper")); target != "../../../bin/helper" {
			t.Errorf("deep lib link = %q", target)
		}
	})
	t.Run("real nested binary untouched", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/command-code")
		writeExecutable(t, appDir, "bin/resources/command-code", "#!/bin/sh\nexit 0\n")
		writeExecutable(t, appDir, "shared/bin/command-code", "#!/bin/sh\nexit 0\n")
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(pathIn(appDir, "bin/resources/command-code"))
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			t.Errorf("nested real binary became symlink: %v %v", info, err)
		}
	})
	t.Run("orphan nested wrapper fails", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/resources/orphan")
		writeExecutable(t, appDir, "shared/bin/orphan", "#!/bin/sh\nexit 0\n")
		err := ReconcileSharunSidecars(appDir, nil)
		if err == nil || !strings.Contains(err.Error(), "Nested sharun wrapper bin/resources/orphan has no bin/orphan wrapper") {
			t.Errorf("orphan error = %v", err)
		}
	})
	t.Run("illegal slot fails", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/command-code")
		wrapHardlink(t, appDir, "lib/gstreamer-1.0/gst-plugin-scanner")
		writeExecutable(t, appDir, "shared/bin/gst-plugin-scanner", "#!/bin/sh\nexit 0\n")
		err := ReconcileSharunSidecars(appDir, nil)
		if err == nil || !strings.Contains(err.Error(), "sharun hardlink outside the legal slots (lib/gstreamer-1.0/gst-plugin-scanner)") {
			t.Errorf("illegal slot error = %v", err)
		}
	})
	t.Run("no sharun no-op", func(t *testing.T) {
		appDir := t.TempDir()
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "#!/bin/sh\nexit 0\n")
		if err := ReconcileSharunSidecars(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Lstat(pathIn(appDir, "bin/resources/opencode-cli")); info.Mode()&os.ModeSymlink != 0 {
			t.Error("file became symlink without sharun")
		}
	})
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func simulateQuickSharun(t *testing.T, appDir string) {
	t.Helper()
	if err := os.Remove(pathIn(appDir, "bin/resources/opencode-cli")); err != nil {
		t.Fatal(err)
	}
	wrapHardlink(t, appDir, "bin/resources/opencode-cli")
	wrapHardlink(t, appDir, "bin/opencode-cli")
	writeExecutable(t, appDir, "shared/bin/opencode-cli", "patched-real")
}

func TestHostHelpersStashAndRestore(t *testing.T) {
	helpers := []string{"bin/resources/opencode-cli"}
	t.Run("stash records auto top", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := StashHostHelpers(appDir, workDir, helpers); err != nil {
			t.Fatal(err)
		}
		stashed := pathIn(workDir, "host-helpers/bin/resources/opencode-cli")
		if data, _ := os.ReadFile(stashed); string(data) != "pristine-cli" {
			t.Errorf("stash content = %q", data)
		}
		tops, _ := os.ReadFile(pathIn(workDir, "host-helpers/.auto-tops"))
		if string(tops) != "opencode-cli\n" {
			t.Errorf("auto tops = %q", tops)
		}
	})
	t.Run("pre-existing top not marked", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		writeExecutable(t, appDir, "bin/opencode-cli", "top-real")
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := StashHostHelpers(appDir, workDir, helpers); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(pathIn(workDir, "host-helpers/.auto-tops")); !os.IsNotExist(err) {
			t.Errorf("auto-tops exists for pre-existing top")
		}
	})
	t.Run("missing helper fails", func(t *testing.T) {
		err := StashHostHelpers(t.TempDir(), t.TempDir(), helpers)
		if err == nil || !strings.Contains(err.Error(), "host helper bin/resources/opencode-cli") {
			t.Errorf("missing helper error = %v", err)
		}
	})
	t.Run("no helpers no dir", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		if err := StashHostHelpers(appDir, workDir, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(pathIn(workDir, "host-helpers")); !os.IsNotExist(err) {
			t.Errorf("stash dir created with no helpers")
		}
	})
	t.Run("restore drops auto wrappers", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		makeSharun(t, appDir)
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := StashHostHelpers(appDir, workDir, helpers); err != nil {
			t.Fatal(err)
		}
		simulateQuickSharun(t, appDir)
		if err := RestoreHostHelpers(appDir, workDir, helpers, nil); err != nil {
			t.Fatal(err)
		}
		dest := pathIn(appDir, "bin/resources/opencode-cli")
		info, err := os.Lstat(dest)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			t.Errorf("restored dest mode = %v, %v", info, err)
		}
		if data, _ := os.ReadFile(dest); string(data) != "pristine-cli" {
			t.Errorf("restored content = %q", data)
		}
		if info.Mode().Perm()&0o111 == 0 || sameFile(dest, pathIn(appDir, "sharun")) {
			t.Errorf("restored helper mode/inode wrong")
		}
		for _, removed := range []string{"bin/opencode-cli", "shared/bin/opencode-cli"} {
			if _, err := os.Stat(pathIn(appDir, removed)); !os.IsNotExist(err) {
				t.Errorf("%s survived restore", removed)
			}
		}
	})
	t.Run("restore over symlink", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		makeSharun(t, appDir)
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := StashHostHelpers(appDir, workDir, helpers); err != nil {
			t.Fatal(err)
		}
		simulateQuickSharun(t, appDir)
		dest := pathIn(appDir, "bin/resources/opencode-cli")
		if err := os.Remove(dest); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../opencode-cli", dest); err != nil {
			t.Fatal(err)
		}
		if err := RestoreHostHelpers(appDir, workDir, helpers, nil); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(dest); string(data) != "pristine-cli" {
			t.Errorf("restored over symlink content = %q", data)
		}
		if _, err := os.Stat(pathIn(appDir, "bin/opencode-cli")); !os.IsNotExist(err) {
			t.Errorf("top wrapper survived")
		}
	})
	t.Run("restore drops shared duplicate for top-level helper", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		makeSharun(t, appDir)
		writeExecutable(t, appDir, "bin/opencode-cli", "pristine-cli")
		topHelpers := []string{"bin/opencode-cli"}
		if err := StashHostHelpers(appDir, workDir, topHelpers); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(pathIn(appDir, "bin/opencode-cli")); err != nil {
			t.Fatal(err)
		}
		wrapHardlink(t, appDir, "bin/opencode-cli")
		writeExecutable(t, appDir, "shared/bin/opencode-cli", "patched-real")
		if err := RestoreHostHelpers(appDir, workDir, topHelpers, nil); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(pathIn(appDir, "bin/opencode-cli")); string(data) != "pristine-cli" {
			t.Errorf("restored top-level helper = %q", data)
		}
		if _, err := os.Stat(pathIn(appDir, "shared/bin/opencode-cli")); !os.IsNotExist(err) {
			t.Errorf("shared/bin duplicate survived restore")
		}
	})
	t.Run("restore keeps pre-existing top", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		makeSharun(t, appDir)
		writeExecutable(t, appDir, "bin/opencode-cli", "top-real")
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := StashHostHelpers(appDir, workDir, helpers); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(pathIn(appDir, "bin/opencode-cli")); err != nil {
			t.Fatal(err)
		}
		wrapHardlink(t, appDir, "bin/opencode-cli")
		if err := os.Remove(pathIn(appDir, "bin/resources/opencode-cli")); err != nil {
			t.Fatal(err)
		}
		wrapHardlink(t, appDir, "bin/resources/opencode-cli")
		writeExecutable(t, appDir, "shared/bin/opencode-cli", "patched-real")
		if err := RestoreHostHelpers(appDir, workDir, helpers, nil); err != nil {
			t.Fatal(err)
		}
		if !sameFile(pathIn(appDir, "bin/opencode-cli"), pathIn(appDir, "sharun")) {
			t.Error("pre-existing top wrapper was removed")
		}
		if _, err := os.Stat(pathIn(appDir, "shared/bin/opencode-cli")); err != nil {
			t.Error("pre-existing shared copy was removed")
		}
	})
	t.Run("refuses non-sharun top", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		makeSharun(t, appDir)
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := StashHostHelpers(appDir, workDir, helpers); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(pathIn(appDir, "bin/resources/opencode-cli")); err != nil {
			t.Fatal(err)
		}
		wrapHardlink(t, appDir, "bin/resources/opencode-cli")
		writeExecutable(t, appDir, "bin/opencode-cli", "not-a-wrapper")
		writeExecutable(t, appDir, "shared/bin/opencode-cli", "patched-real")
		err := RestoreHostHelpers(appDir, workDir, helpers, nil)
		if err == nil || !strings.Contains(err.Error(), "Refusing to remove non-sharun top-level file") {
			t.Errorf("non-sharun top error = %v", err)
		}
	})
	t.Run("no stash no-op", func(t *testing.T) {
		appDir := t.TempDir()
		writeExecutable(t, appDir, "bin/resources/opencode-cli", "pristine-cli")
		if err := RestoreHostHelpers(appDir, t.TempDir(), nil, nil); err != nil {
			t.Fatal(err)
		}
	})
}

func TestQuickSharunEnv(t *testing.T) {
	d := workspaceDescriptor()
	hooks := []string{"fix-namespaces.hook"}
	d.QuickSharun.Hooks = &hooks
	var env descriptor.EnvMap
	if err := env.UnmarshalJSON([]byte("{\"DEPLOY_OPENGL\":\"1\",\"DEPLOY_VULKAN\":\"1\"}")); err != nil {
		t.Fatal(err)
	}
	d.QuickSharun.Env = &env
	values, notes := QuickSharunEnv(d, "")
	if values["ADD_HOOKS"] != "fix-namespaces.hook" || values["DEPLOY_OPENGL"] != "1" || values["DEPLOY_VULKAN"] != "1" {
		t.Errorf("env = %v", values)
	}
	if len(notes) != 3 {
		t.Errorf("notes = %v", notes)
	}
	values, _ = QuickSharunEnv(d, "vulkan-check.hook")
	if values["ADD_HOOKS"] != "vulkan-check.hook:fix-namespaces.hook" {
		t.Errorf("appended hooks = %q", values["ADD_HOOKS"])
	}
	empty := workspaceDescriptor()
	values, notes = QuickSharunEnv(empty, "")
	if len(values) != 0 || len(notes) != 0 {
		t.Errorf("empty env = %v notes = %v", values, notes)
	}
}

func TestCollectTargets(t *testing.T) {
	t.Run("deb files and library", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		library := pathIn(workDir, "libtray.so.1")
		if err := os.WriteFile(library, []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
		d := workspaceDescriptor()
		d.Payload = &descriptor.DebFilesPayload{Kind: "deb-files", Files: []string{"usr/bin/app", "usr/bin/helper"}}
		d.QuickSharun.Libraries = &[]string{library}
		targets, err := CollectTargets(d, appDir)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{pathIn(appDir, "bin/app"), pathIn(appDir, "bin/helper"), library}
		if strings.Join(targets, "|") != strings.Join(want, "|") {
			t.Errorf("targets = %v, want %v", targets, want)
		}
	})
	t.Run("tree glob and empty", func(t *testing.T) {
		appDir := t.TempDir()
		d := workspaceDescriptor()
		d.Payload = &descriptor.AppImageTreePayload{Kind: "appimage-tree"}
		if _, err := CollectTargets(d, appDir); err == nil || !strings.Contains(err.Error(), "No staged binaries") {
			t.Errorf("empty tree error = %v", err)
		}
		writeExecutable(t, appDir, "bin/electron-app", "#!/bin/sh\nexit 0\n")
		targets, err := CollectTargets(d, appDir)
		if err != nil || len(targets) != 1 || targets[0] != pathIn(appDir, "bin/electron-app") {
			t.Errorf("tree targets = (%v, %v)", targets, err)
		}
	})
	t.Run("runtime target and errors", func(t *testing.T) {
		appDir := t.TempDir()
		writeExecutable(t, appDir, "lib/App/resources/node/node", "node")
		d := workspaceDescriptor()
		d.Payload = &descriptor.DebFilesPayload{Kind: "deb-files", Files: []string{"usr/bin/app"}}
		d.QuickSharun.Targets = &[]string{"lib/App/resources/node/node"}
		targets, err := CollectTargets(d, appDir)
		if err != nil || strings.Join(targets, "|") != pathIn(appDir, "bin/app")+"|"+pathIn(appDir, "lib/App/resources/node/node") {
			t.Errorf("runtime target = (%v, %v)", targets, err)
		}
		d.QuickSharun.Targets = &[]string{"lib/missing/node"}
		if _, err := CollectTargets(d, appDir); err == nil || !strings.Contains(err.Error(), "Missing quick-sharun target") {
			t.Errorf("missing target error = %v", err)
		}
		d.QuickSharun.Targets = nil
		d.QuickSharun.Libraries = &[]string{"/does/not/exist/libtray.so.1"}
		if _, err := CollectTargets(d, appDir); err == nil || !strings.Contains(err.Error(), "Missing quick-sharun library") {
			t.Errorf("missing library error = %v", err)
		}
	})
}

func TestLinkAppDirEntries(t *testing.T) {
	t.Run("relative symlink", func(t *testing.T) {
		appDir := t.TempDir()
		writeHelperFile(t, appDir, "bin/resources/bin/app-helper", "#!/bin/sh\nexit 0\n")
		d := workspaceDescriptor()
		d.AppDirLinks = []descriptor.AppDirLink{{Link: "resources", Target: "bin/resources"}}
		if err := LinkAppDirEntries(appDir, d, nil); err != nil {
			t.Fatal(err)
		}
		if target, _ := os.Readlink(pathIn(appDir, "resources")); target != "bin/resources" {
			t.Errorf("link = %q", target)
		}
	})
	t.Run("nested link", func(t *testing.T) {
		appDir := t.TempDir()
		writeHelperFile(t, appDir, "bin/resources/app.asar", "asar")
		d := workspaceDescriptor()
		d.AppDirLinks = []descriptor.AppDirLink{{Link: "compat/resources", Target: "bin/resources"}}
		if err := LinkAppDirEntries(appDir, d, nil); err != nil {
			t.Fatal(err)
		}
		if target, _ := os.Readlink(pathIn(appDir, "compat/resources")); target != "../bin/resources" {
			t.Errorf("nested link = %q", target)
		}
	})
	t.Run("missing target", func(t *testing.T) {
		d := workspaceDescriptor()
		d.AppDirLinks = []descriptor.AppDirLink{{Link: "resources", Target: "bin/missing"}}
		err := LinkAppDirEntries(t.TempDir(), d, nil)
		if err == nil || !strings.Contains(err.Error(), "Missing AppDir link target: bin/missing") {
			t.Errorf("missing target error = %v", err)
		}
	})
	t.Run("existing link path", func(t *testing.T) {
		appDir := t.TempDir()
		writeHelperFile(t, appDir, "resources", "already here")
		d := workspaceDescriptor()
		d.AppDirLinks = []descriptor.AppDirLink{{Link: "resources", Target: "bin"}}
		err := LinkAppDirEntries(appDir, d, nil)
		if err == nil || !strings.Contains(err.Error(), "AppDir link already exists: resources") {
			t.Errorf("existing link error = %v", err)
		}
	})
	t.Run("no links no-op", func(t *testing.T) {
		appDir := t.TempDir()
		if err := LinkAppDirEntries(appDir, workspaceDescriptor(), nil); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(appDir)
		if len(entries) != 0 {
			t.Errorf("entries = %v", entries)
		}
	})
}

func TestLinkRuntimeTargets(t *testing.T) {
	d := workspaceDescriptor()
	d.QuickSharun.Targets = &[]string{"lib/App/resources/node/node"}
	seed := func(t *testing.T, appDir string) {
		t.Helper()
		makeSharun(t, appDir)
		wrapHardlink(t, appDir, "bin/node")
		writeExecutable(t, appDir, "shared/bin/node", "#!/bin/sh\nexit 0\n")
		writeExecutable(t, appDir, "lib/App/resources/node/node", "node")
	}
	t.Run("points at wrapper", func(t *testing.T) {
		appDir := t.TempDir()
		seed(t, appDir)
		if err := LinkRuntimeTargets(appDir, d, nil); err != nil {
			t.Fatal(err)
		}
		target := pathIn(appDir, "lib/App/resources/node/node")
		link, err := os.Readlink(target)
		if err != nil || strings.HasPrefix(link, "/") {
			t.Errorf("runtime link = (%q, %v)", link, err)
		}
		if err := LinkRuntimeTargets(appDir, d, nil); err != nil {
			t.Fatal(err)
		}
		if again, _ := os.Readlink(target); again != link {
			t.Errorf("second link = %q, want %q", again, link)
		}
	})
	t.Run("missing wrapper", func(t *testing.T) {
		appDir := t.TempDir()
		makeSharun(t, appDir)
		writeExecutable(t, appDir, "shared/bin/node", "#!/bin/sh\nexit 0\n")
		writeExecutable(t, appDir, "lib/App/resources/node/node", "node")
		err := LinkRuntimeTargets(appDir, d, nil)
		if err == nil || !strings.Contains(err.Error(), "Runtime target lib/App/resources/node/node has no sharun wrapper at bin/node") {
			t.Errorf("missing wrapper error = %v", err)
		}
	})
}

func TestShimBundleLibexec(t *testing.T) {
	marker := "generated by the tapbuild pipeline: runs the bundled-loader wrapper"
	makeRecording := func(t *testing.T, appDir string) {
		t.Helper()
		writeExecutable(t, appDir, "sharun", "#!/bin/sh\nprintf \"args=%s APPDIR=%s SHARUN_DIR=%s\\n\" \"$*\" \"${APPDIR:-}\" \"${SHARUN_DIR:-}\" >> \"$ARGS_LOG\"\n")
	}
	t.Run("shim runs wrapper with arguments", func(t *testing.T) {
		appDir := t.TempDir()
		workDir := t.TempDir()
		makeRecording(t, appDir)
		wrapHardlink(t, appDir, "bin/zed-editor")
		writeExecutable(t, appDir, "libexec/zed-editor", "pristine-editor-binary")
		writeExecutable(t, appDir, "shared/bin/zed-editor", "patched-editor-binary")
		if err := ShimBundleLibexec(appDir, nil); err != nil {
			t.Fatal(err)
		}
		shim := pathIn(appDir, "libexec/zed-editor")
		info, err := os.Lstat(shim)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			t.Errorf("shim is not a regular file")
		}
		content, _ := os.ReadFile(shim)
		if !strings.HasPrefix(string(content), "#!/bin/sh\n") || !strings.Contains(string(content), "exec \"${appdir}/bin/zed-editor\" \"$@\"") {
			t.Errorf("shim content = %q", content)
		}
		argsLog := pathIn(workDir, "args.log")
		cmd := exec.Command(shim, "zed-cli:///tmp/socket")
		cmd.Env = append(os.Environ(), "ARGS_LOG="+argsLog, "APPDIR=/not-the-appdir", "SHARUN_DIR=/not-the-appdir")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("shim run = (%v, %q)", err, output)
		}
		logged, _ := os.ReadFile(argsLog)
		if !strings.Contains(string(logged), "args=zed-cli:///tmp/socket ") || !strings.Contains(string(logged), "APPDIR="+appDir+" ") || !strings.Contains(string(logged), "SHARUN_DIR="+appDir+"\n") {
			t.Errorf("args log = %q", logged)
		}
		first := string(content)
		if err := ShimBundleLibexec(appDir, nil); err != nil {
			t.Fatal(err)
		}
		second, _ := os.ReadFile(shim)
		if string(second) != first {
			t.Errorf("second shim run changed content")
		}
	})
	t.Run("unwrapped left alone", func(t *testing.T) {
		appDir := t.TempDir()
		makeRecording(t, appDir)
		writeExecutable(t, appDir, "libexec/helper", "pristine-helper")
		if err := ShimBundleLibexec(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(pathIn(appDir, "libexec/helper")); string(data) != "pristine-helper" {
			t.Errorf("helper changed: %q", data)
		}
	})
	t.Run("no sharun no-op", func(t *testing.T) {
		appDir := t.TempDir()
		writeExecutable(t, appDir, "libexec/zed-editor", "pristine-editor-binary")
		writeExecutable(t, appDir, "bin/zed-editor", "plain-wrapper")
		if err := ShimBundleLibexec(appDir, nil); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(pathIn(appDir, "libexec/zed-editor")); string(data) != "pristine-editor-binary" {
			t.Errorf("editor changed: %q", data)
		}
	})
	t.Run("missing shared sibling", func(t *testing.T) {
		appDir := t.TempDir()
		makeRecording(t, appDir)
		wrapHardlink(t, appDir, "bin/zed-editor")
		writeExecutable(t, appDir, "libexec/zed-editor", "pristine-editor-binary")
		err := ShimBundleLibexec(appDir, nil)
		if err == nil || !strings.Contains(err.Error(), "Missing shared/bin/zed-editor") {
			t.Errorf("missing sibling error = %v", err)
		}
	})
	_ = marker
}

func writeHelperFile(t *testing.T, root, relative, content string) {
	t.Helper()
	writeTestFile(t, root, relative, []byte(content))
}
