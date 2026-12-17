package core

import "fmt"

// Architecture is the deb/normalized architecture spelling.
type Architecture string

const (
	Amd64 Architecture = "amd64"
	Arm64 Architecture = "arm64"
)

var Architectures = []Architecture{Amd64, Arm64}

// AppImageArch is the AppImage filename arch suffix.
var AppImageArch = map[Architecture]string{
	Amd64: "x86_64",
	Arm64: "aarch64",
}

// BrewArch is the Homebrew cask arch symbol spelling.
var BrewArch = map[Architecture]string{
	Amd64: "x86_64",
	Arm64: "arm64",
}

func ArchitectureValue(value any) (Architecture, bool) {
	switch value {
	case Amd64, "amd64":
		return Amd64, true
	case Arm64, "arm64":
		return Arm64, true
	default:
		return "", false
	}
}

// ResolveArchitecture maps every spelling a host or CI may hand us to the
// pipeline architecture.
func ResolveArchitecture(value string) (Architecture, error) {
	switch value {
	case "amd64", "x86_64":
		return Amd64, nil
	case "arm64", "aarch64":
		return Arm64, nil
	default:
		return "", fmt.Errorf("Unsupported AppImage architecture: %s (upstream packages support amd64 and arm64 only)", value)
	}
}

// ResolveBrewArch maps a cask depends_on arch symbol back to the pipeline arch.
func ResolveBrewArch(value string) (Architecture, error) {
	switch value {
	case "x86_64":
		return Amd64, nil
	case "arm64":
		return Arm64, nil
	default:
		return "", fmt.Errorf("unsupported depends_on arch: %s", value)
	}
}
