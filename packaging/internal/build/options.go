package build

import (
	"os"
	"strconv"
)

// SmokeOptions holds the smoke-gate timeouts.
type SmokeOptions struct {
	TimeoutSeconds int
	DefunctSeconds int
}

// DefaultSmokeOptions returns the smoke-gate defaults.
func DefaultSmokeOptions() SmokeOptions {
	return SmokeOptions{TimeoutSeconds: 20, DefunctSeconds: 3}
}

// Options holds the build-stage inputs that come from the caller's environment.
type Options struct {
	TargetArch              string
	PackageVersion          string
	RequestedVersion        string
	GitHubToken             string
	GHToken                 string
	WorkDirOverride         string
	DistDirOverride         string
	AppDirOverride          string
	AppImageTool            string
	SquashfsMetadataSidecar string
	AddHooks                string
	LDLibraryPath           string
	Smoke                   SmokeOptions
}

func parseSeconds(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return fallback
		}
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

// OptionsFromEnv reads the build-stage environment once at the entrypoint.
func OptionsFromEnv(getenv func(string) string) Options {
	if getenv == nil {
		getenv = os.Getenv
	}
	defaults := DefaultSmokeOptions()
	return Options{
		TargetArch:              getenv("TARGET_ARCH"),
		PackageVersion:          getenv("PACKAGE_VERSION"),
		RequestedVersion:        getenv("REQUESTED_VERSION"),
		GitHubToken:             getenv("GITHUB_TOKEN"),
		GHToken:                 getenv("GH_TOKEN"),
		WorkDirOverride:         getenv("WORK_DIR_OVERRIDE"),
		DistDirOverride:         getenv("DIST_DIR_OVERRIDE"),
		AppDirOverride:          getenv("APPIMAGE_APPDIR_OVERRIDE"),
		AppImageTool:            getenv("APPIMAGETOOL"),
		SquashfsMetadataSidecar: getenv("SQUASHFS_METADATA_SIDECAR"),
		AddHooks:                getenv("ADD_HOOKS"),
		LDLibraryPath:           getenv("LD_LIBRARY_PATH"),
		Smoke: SmokeOptions{
			TimeoutSeconds: parseSeconds(getenv("SMOKE_TIMEOUT"), defaults.TimeoutSeconds),
			DefunctSeconds: parseSeconds(getenv("SMOKE_DEFUNCT_SECONDS"), defaults.DefunctSeconds),
		},
	}
}

func (o Options) metadataSidecar() string {
	if o.SquashfsMetadataSidecar == "" {
		return "1"
	}
	return o.SquashfsMetadataSidecar
}

func (o SmokeOptions) withDefaults() SmokeOptions {
	defaults := DefaultSmokeOptions()
	if o.TimeoutSeconds == 0 {
		o.TimeoutSeconds = defaults.TimeoutSeconds
	}
	if o.DefunctSeconds == 0 {
		o.DefunctSeconds = defaults.DefunctSeconds
	}
	return o
}
