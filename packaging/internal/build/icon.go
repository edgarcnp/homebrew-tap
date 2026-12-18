package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

// InstallIcon copies the descriptor's icon into the AppDir root and hicolor dir.
func InstallIcon(ws *Workspace) error {
	d := ws.Descriptor
	size := d.Icon.Size
	base := d.Icon.Base
	if base == "" {
		base = "payload"
	}
	var upstream string
	if base == "app" {
		upstream = filepath.Join(ws.RepoRoot, d.SourceDir, d.Icon.Source)
	} else {
		upstream = filepath.Join(ws.PayloadRoot, d.Icon.Source)
		if info, err := os.Stat(upstream); (err != nil || !info.Mode().IsRegular()) && descriptor.PayloadKind(d.Payload) == "tarball-tree" {
			root, err := PayloadTarballRoot(d, ws.PayloadRoot)
			if err != nil {
				return err
			}
			upstream = filepath.Join(ws.PayloadRoot, root, d.Icon.Source)
		}
	}
	info, err := os.Stat(upstream)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("Missing upstream icon: %s", upstream)
	}
	name := filepath.Base(upstream)
	extension := "png"
	if index := strings.LastIndex(name, "."); index >= 0 {
		extension = name[index+1:]
	}
	destinations := []string{
		filepath.Join(ws.AppDir, ws.PackageName+"."+extension),
		filepath.Join(ws.AppDir, "share", "icons", "hicolor", size, "apps", ws.PackageName+"."+extension),
	}
	for _, destination := range destinations {
		if err := copyFileContents(upstream, destination, 0o644); err != nil {
			return err
		}
	}
	return nil
}
