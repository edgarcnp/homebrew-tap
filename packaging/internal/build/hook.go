package build

import (
	_ "embed"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

//go:embed assets/wayland-only.hook
var WaylandOnlyHook []byte

// FinalizeAppEmbedded is FinalizeApp using the embedded Wayland-only hook.
func FinalizeAppEmbedded(d *descriptor.AppImageDescriptor, appDirPath, appsDir string) ([]string, error) {
	return finalizeApp(d, appDirPath, appsDir, "", WaylandOnlyHook)
}
