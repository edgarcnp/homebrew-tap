package build

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/testutil"
)

func testRepoRoot(t *testing.T) string {
	t.Helper()
	return testutil.RepoRoot(t)
}

func TestRenderDesktopEntryEveryAppTemplate(t *testing.T) {
	repo := core.Repo{Root: testRepoRoot(t)}
	for _, app := range descriptor.ListApps(repo, "appimage") {
		loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		rendered, err := RenderDesktopEntry(loaded, "1.2.3", repo.AppsDir())
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		if regexp.MustCompile("__[A-Z_]+__").MatchString(rendered) {
			t.Errorf("%s: leftover token in %q", app, rendered)
		}
		lines := strings.Split(rendered, "\n")
		hasLine := func(want string) bool {
			for _, line := range lines {
				if line == want {
					return true
				}
			}
			return false
		}
		if !hasLine("Name=" + loaded.DisplayName) {
			t.Errorf("%s: missing Name line", app)
		}
		if !hasLine("Comment=" + loaded.Comment) {
			t.Errorf("%s: missing Comment line", app)
		}
		if !hasLine("Icon=" + loaded.Cask) {
			t.Errorf("%s: missing Icon line", app)
		}
		if !hasLine("Type=Application") {
			t.Errorf("%s: missing Type=Application", app)
		}
		if !hasLine("X-AppImage-Version=1.2.3") {
			t.Errorf("%s: missing version line", app)
		}
		if !strings.HasSuffix(rendered, "\n") {
			t.Errorf("%s: missing trailing newline", app)
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "Exec=") {
				goto execFound
			}
		}
		t.Errorf("%s: missing Exec line", app)
	execFound:
	}
}

func TestRenderDesktopEntryLiteralSubstitution(t *testing.T) {
	repo := core.Repo{Root: testRepoRoot(t)}
	loaded, err := descriptor.LoadAppImageDescriptor(repo, "vscode")
	if err != nil {
		t.Fatal(err)
	}
	loaded.DisplayName = "Code & Co. / [x]"
	rendered, err := RenderDesktopEntry(loaded, "1.0.0", repo.AppsDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "\nName=Code & Co. / [x]\n") {
		t.Errorf("rendered = %q", rendered)
	}
}

func TestRenderDesktopEntryRejectsBadInput(t *testing.T) {
	repo := core.Repo{Root: testRepoRoot(t)}
	loaded, err := descriptor.LoadAppImageDescriptor(repo, "vscode")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RenderDesktopEntry(loaded, "1.0.0\nPath=/etc", repo.AppsDir()); err == nil || !strings.Contains(err.Error(), "newlines or NUL") {
		t.Errorf("newline version error = %v", err)
	}
	if _, err := RenderDesktopEntry(loaded, "1.0.0;rm -rf /", repo.AppsDir()); err == nil || !strings.Contains(err.Error(), "Unsafe desktop entry version") {
		t.Errorf("unsafe version error = %v", err)
	}
	missing := *loaded
	missing.DesktopTemplate = "templates/absent.desktop"
	if _, err := RenderDesktopEntry(&missing, "1.0.0", repo.AppsDir()); err == nil || !strings.Contains(err.Error(), "Missing desktop template") {
		t.Errorf("missing template error = %v", err)
	}
}

func TestRenderDesktopEntryRejectsTemplateDefects(t *testing.T) {
	appsDir := t.TempDir()
	writeTestFile(t, appsDir, "app/templates/unknown.desktop", []byte("[Desktop Entry]\nName=__PACKAGE_DISPLAY_NAME__\nComment=c\nExec=x\nIcon=app\nType=Application\nExtra=__UNKNOWN__\n"))
	writeTestFile(t, appsDir, "app/templates/missing-key.desktop", []byte("[Desktop Entry]\nName=__PACKAGE_DISPLAY_NAME__\nComment=c\nExec=x\nIcon=app\n"))
	app := &descriptor.AppImageDescriptor{ID: "app", Cask: "app", DisplayName: "App", Comment: "c", DesktopTemplate: "templates/unknown.desktop"}
	if _, err := RenderDesktopEntry(app, "1.0.0", appsDir); err == nil || !strings.Contains(err.Error(), "unsubstituted token") {
		t.Errorf("unknown token error = %v", err)
	}
	app.DesktopTemplate = "templates/missing-key.desktop"
	if _, err := RenderDesktopEntry(app, "1.0.0", appsDir); err == nil || !strings.Contains(err.Error(), "missing a Type=Application entry") {
		t.Errorf("missing key error = %v", err)
	}
}

func TestWriteDesktopEntry(t *testing.T) {
	repo := core.Repo{Root: testRepoRoot(t)}
	loaded, err := descriptor.LoadAppImageDescriptor(repo, "vscode")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	destination := filepath.Join(dir, "vscode.desktop")
	if err := WriteDesktopEntry(loaded, "1.2.3", repo.AppsDir(), destination); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 644", info.Mode().Perm())
	}
	data, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\nName=Visual Studio Code\n") {
		t.Errorf("desktop entry = %q", data)
	}
}

func TestLauncherID(t *testing.T) {
	if got := LauncherID(&descriptor.AppImageDescriptor{Cask: "gitcomet"}); got != "gitcomet" {
		t.Errorf("LauncherID without desktopId = %q", got)
	}
	if got := LauncherID(&descriptor.AppImageDescriptor{Cask: "gitcomet", DesktopID: "custom"}); got != "custom" {
		t.Errorf("LauncherID with desktopId = %q", got)
	}
}
