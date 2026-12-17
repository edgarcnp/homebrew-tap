package arch_test

import (
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
)

func TestArchitectureTables(t *testing.T) {
	if arch.AppImageArch[arch.Amd64] != "x86_64" || arch.AppImageArch[arch.Arm64] != "aarch64" {
		t.Fatalf("AppImageArch = %v", arch.AppImageArch)
	}
	if arch.BrewArch[arch.Amd64] != "x86_64" || arch.BrewArch[arch.Arm64] != "arm64" {
		t.Fatalf("BrewArch = %v", arch.BrewArch)
	}
	cases := map[string]arch.Architecture{
		"amd64": arch.Amd64, "x86_64": arch.Amd64,
		"arm64": arch.Arm64, "aarch64": arch.Arm64,
	}
	for input, want := range cases {
		got, err := arch.ResolveArchitecture(input)
		if err != nil || got != want {
			t.Errorf("ResolveArchitecture(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := arch.ResolveArchitecture("riscv64"); err == nil || !strings.Contains(err.Error(), "Unsupported AppImage architecture") {
		t.Errorf("ResolveArchitecture(riscv64) error = %v", err)
	}
	if got, err := arch.ResolveBrewArch("x86_64"); err != nil || got != arch.Amd64 {
		t.Errorf("ResolveBrewArch(x86_64) = %q, %v", got, err)
	}
	if _, err := arch.ResolveBrewArch("i686"); err == nil || !strings.Contains(err.Error(), "unsupported depends_on arch") {
		t.Errorf("ResolveBrewArch(i686) error = %v", err)
	}
}
