package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
)

func iconFileInside(root, relative string) (string, error) {
	candidate := filepath.Join(root, relative)
	full, err := resolveInside(root, candidate, "icon", true)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("Missing upstream icon: %s", candidate)
	}
	return full, nil
}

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
		root := filepath.Join(ws.RepoRoot, d.SourceDir)
		var err error
		upstream, err = iconFileInside(root, d.Icon.Source)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("Missing upstream icon: %s", filepath.Join(root, d.Icon.Source))
			}
			return err
		}
	} else {
		var err error
		upstream, err = iconFileInside(ws.PayloadRoot, d.Icon.Source)
		if os.IsNotExist(err) && descriptor.PayloadKind(d.Payload) == "tarball-tree" {
			root, rootErr := PayloadTarballRoot(d, ws.PayloadRoot)
			if rootErr != nil {
				return rootErr
			}
			upstream, err = iconFileInside(filepath.Join(ws.PayloadRoot, root), d.Icon.Source)
			if err != nil && os.IsNotExist(err) {
				return fmt.Errorf("Missing upstream icon: %s", filepath.Join(ws.PayloadRoot, root, d.Icon.Source))
			}
		} else if err != nil && os.IsNotExist(err) {
			return fmt.Errorf("Missing upstream icon: %s", filepath.Join(ws.PayloadRoot, d.Icon.Source))
		}
		if err != nil {
			return err
		}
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
