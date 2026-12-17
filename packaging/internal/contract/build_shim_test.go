package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestBuildShimRoutesToGoBinary(t *testing.T) {
	root := repoRoot(t)
	appsDir := filepath.Join(root, "packaging", "apps")
	entries, err := os.ReadDir(appsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		shim := filepath.Join(appsDir, entry.Name(), "build.sh")
		if _, err := os.Stat(shim); err != nil {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "args")
			bin := filepath.Join(dir, "tapbuild")
			writeExecutable(t, bin, "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$TAPBUILD_SHIM_LOG\"\n")
			res := runScript(t, shim, nil, withEnv(os.Environ(), "TAPBUILD_BIN="+bin, "TAPBUILD_SHIM_LOG="+log))
			if res.status != 0 {
				t.Fatalf("status = %d, stderr = %s", res.status, res.stderr)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := string(data), "build --app "+entry.Name()+"\n"; got != want {
				t.Errorf("args = %q, want %q", got, want)
			}
		})
	}
}

func TestBuildShimFailsWhenBinaryMissing(t *testing.T) {
	root := repoRoot(t)
	shim := filepath.Join(root, "packaging", "apps", "zed", "build.sh")
	missing := filepath.Join(t.TempDir(), "missing-tapbuild")
	res := runScript(t, shim, nil, withEnv(os.Environ(), "TAPBUILD_BIN="+missing))
	if res.status == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(res.stderr, "tapbuild binary not found at") {
		t.Errorf("stderr = %q", res.stderr)
	}
}
