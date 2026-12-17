package contract

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type installGoFixture struct {
	dir  string
	tmp  string
	dest string
}

func newInstallGoFixture(t *testing.T, sha256Body string) installGoFixture {
	t.Helper()
	dir := t.TempDir()
	stubs := filepath.Join(dir, "bin")
	tmp := filepath.Join(dir, "tmp")
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(stubs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(stubs, "uname"), "#!/bin/sh\necho x86_64\n")
	writeExecutable(t, filepath.Join(stubs, "curl"), `#!/bin/sh
out=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then
    out="$2"
    shift 2
    continue
  fi
  shift
done
: > "$out"
`)
	writeExecutable(t, filepath.Join(stubs, "sha256sum"), sha256Body)
	writeExecutable(t, filepath.Join(stubs, "tar"), `#!/bin/sh
dir=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-C" ]; then
    dir="$2"
    shift 2
    continue
  fi
  shift
done
mkdir -p "$dir/go/bin"
printf '#!/bin/sh\nif [ "$1" = "env" ]; then echo go1.27.5; else echo "go version go1.27.5"; fi\n' > "$dir/go/bin/go"
chmod 0755 "$dir/go/bin/go"
`)
	return installGoFixture{dir: dir, tmp: tmp, dest: dest}
}

func (f installGoFixture) run(t *testing.T) result {
	t.Helper()
	script := filepath.Join(repoRoot(t), "packaging", "scripts", "install-go.sh")
	env := withEnv(os.Environ(),
		"PATH="+filepath.Join(f.dir, "bin")+":"+os.Getenv("PATH"),
		"TMPDIR="+f.tmp,
	)
	return runScript(t, script, []string{f.dest}, env)
}

func TestInstallGoInstallsAndCleansScratch(t *testing.T) {
	f := newInstallGoFixture(t, "#!/bin/sh\ncat >/dev/null\nexit 0\n")
	res := f.run(t)
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
	out, err := exec.Command(filepath.Join(f.dest, "go", "bin", "go"), "env", "GOVERSION").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "go1.27.5" {
		t.Errorf("GOVERSION = %q", got)
	}
	entries, err := os.ReadDir(f.tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("scratch left behind: %v", entries)
	}
}

func TestInstallGoReplacesExistingToolchainSafely(t *testing.T) {
	f := newInstallGoFixture(t, "#!/bin/sh\ncat >/dev/null\nexit 0\n")
	oldBin := filepath.Join(f.dest, "go", "bin")
	if err := os.MkdirAll(oldBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldBin, "go"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := f.run(t)
	if res.status != 0 {
		t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
	}
	out, err := exec.Command(filepath.Join(f.dest, "go", "bin", "go"), "env", "GOVERSION").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "go1.27.5" {
		t.Errorf("GOVERSION = %q", got)
	}
	entries, err := os.ReadDir(f.dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "go" {
		t.Errorf("dest entries = %v, want only go", entries)
	}
}

func TestInstallGoFailureKeepsExistingToolchain(t *testing.T) {
	f := newInstallGoFixture(t, "#!/bin/sh\ncat >/dev/null\nexit 1\n")
	oldBin := filepath.Join(f.dest, "go", "bin")
	if err := os.MkdirAll(oldBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldBin, "go"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := f.run(t)
	if res.status == 0 {
		t.Fatal("expected failure")
	}
	data, err := os.ReadFile(filepath.Join(oldBin, "go"))
	if err != nil || string(data) != "old" {
		t.Errorf("existing toolchain = (%q, %v), want old", data, err)
	}
}

func TestInstallGoRejectsChecksumMismatchAndCleansUp(t *testing.T) {
	f := newInstallGoFixture(t, "#!/bin/sh\ncat >/dev/null\nexit 1\n")
	res := f.run(t)
	if res.status == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(res.stderr, "Go archive checksum mismatch") {
		t.Errorf("stderr = %q", res.stderr)
	}
	if _, err := os.Stat(filepath.Join(f.dest, "go")); !os.IsNotExist(err) {
		t.Errorf("dest/go exists after failure: %v", err)
	}
	entries, err := os.ReadDir(f.tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("scratch left behind: %v", entries)
	}
}
