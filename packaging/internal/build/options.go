package build

import "os"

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
}

// OptionsFromEnv reads the build-stage environment once at the entrypoint.
func OptionsFromEnv(getenv func(string) string) Options {
	if getenv == nil {
		getenv = os.Getenv
	}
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
	}
}

func (o Options) metadataSidecar() string {
	if o.SquashfsMetadataSidecar == "" {
		return "1"
	}
	return o.SquashfsMetadataSidecar
}
