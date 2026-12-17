package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func writeDesktopEntry(t *testing.T, dir, name, execLine string) {
	t.Helper()
	body := "[Desktop Entry]\nType=Application\nName=" + name + "\nExec=" + execLine + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkDesktopEntries(t *testing.T, app string, applications string) result {
	t.Helper()
	script := filepath.Join(repoRoot(t), "packaging", "scripts", "check-desktop-entries.sh")
	return runScript(t, script, []string{"--app", app, "--applications-dir", applications}, withEnv(os.Environ(), "FBR_BIN="+fbrBin))
}

func TestCheckDesktopEntriesAcceptsCaskEntryAlone(t *testing.T) {
	applications := t.TempDir()
	writeDesktopEntry(t, applications, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	res := checkDesktopEntries(t, "vscode", applications)
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
	if !regexp.MustCompile(`ok vscode: vscode\.desktop`).MatchString(res.stdout) {
		t.Errorf("stdout = %q", res.stdout)
	}
}

func TestCheckDesktopEntriesRejectsDuplicateArtifactEntry(t *testing.T) {
	applications := t.TempDir()
	writeDesktopEntry(t, applications, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	writeDesktopEntry(t, applications, "vscode-alt.desktop", "env DESKTOPINTEGRATION=1 /home/edgarcnp/Applications/vscode-1.2.3-x86_64.AppImage %F")
	res := checkDesktopEntries(t, "vscode", applications)
	if res.status != 1 {
		t.Fatalf("status = %d, want 1", res.status)
	}
	if !regexp.MustCompile(`vscode: 2 desktop entries for one app: vscode-alt\.desktop vscode\.desktop`).MatchString(res.stderr) {
		t.Errorf("stderr = %q", res.stderr)
	}
}

func TestCheckDesktopEntriesRejectsArtifactEntryAlone(t *testing.T) {
	applications := t.TempDir()
	writeDesktopEntry(t, applications, "vscode-alt.desktop", "env DESKTOPINTEGRATION=1 /home/edgarcnp/Applications/vscode-1.2.3-x86_64.AppImage %F")
	res := checkDesktopEntries(t, "vscode", applications)
	if res.status != 1 {
		t.Fatalf("status = %d, want 1", res.status)
	}
	if !regexp.MustCompile(`vscode: expected vscode\.desktop, found vscode-alt\.desktop`).MatchString(res.stderr) {
		t.Errorf("stderr = %q", res.stderr)
	}
}

func TestCheckDesktopEntriesRejectsMissingEntry(t *testing.T) {
	applications := t.TempDir()
	res := checkDesktopEntries(t, "vscode", applications)
	if res.status != 1 {
		t.Fatalf("status = %d, want 1", res.status)
	}
	if !regexp.MustCompile(`vscode: no desktop entry in `).MatchString(res.stderr) {
		t.Errorf("stderr = %q", res.stderr)
	}
}

func TestCheckDesktopEntriesIgnoresOtherApps(t *testing.T) {
	applications := t.TempDir()
	writeDesktopEntry(t, applications, "vscode.desktop", "\"/home/linuxbrew/.linuxbrew/bin/code\" %F")
	writeDesktopEntry(t, applications, "zed.desktop", "\"/home/linuxbrew/.linuxbrew/bin/zed\" %F")
	res := checkDesktopEntries(t, "vscode", applications)
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
}
