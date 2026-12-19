package build

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

// ExtractPayload unpacks the resolved payload into PAYLOAD_ROOT.
func ExtractPayload(ctx context.Context, ws *Workspace) error {
	d := ws.Descriptor
	switch d.Payload.(type) {
	case *descriptor.AppImageTreePayload:
		payloadDir := filepath.Join(ws.WorkDir, "extracted")
		if err := os.RemoveAll(payloadDir); err != nil {
			return err
		}
		if err := os.MkdirAll(payloadDir, 0o755); err != nil {
			return err
		}
		info, err := os.Stat(ws.PayloadPath)
		if err != nil {
			return fmt.Errorf("Missing payload: %s", ws.PayloadPath)
		}
		if err := os.Chmod(ws.PayloadPath, info.Mode().Perm()|0o111); err != nil {
			return err
		}
		if err := ws.Runner.Run(ctx, CommandSpec{
			Name:   ws.PayloadPath,
			Args:   []string{"--appimage-extract"},
			Dir:    payloadDir,
			Stdout: io.Discard,
		}); err != nil {
			return fmt.Errorf("upstream AppImage extraction failed: %w", err)
		}
		root := filepath.Join(payloadDir, "squashfs-root")
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return fmt.Errorf("upstream AppImage extracted to no squashfs-root")
		}
		ws.PayloadRoot = root
		return nil
	case *descriptor.DebTreePayload, *descriptor.DebFilesPayload:
		debPayload := filepath.Join(ws.WorkDir, "deb-payload")
		if err := os.RemoveAll(debPayload); err != nil {
			return err
		}
		if err := os.MkdirAll(debPayload, 0o755); err != nil {
			return err
		}
		actualArch, err := ws.Runner.Output(ctx, CommandSpec{
			Name: "dpkg-deb",
			Args: []string{"-f", ws.PayloadPath, "Architecture"},
		})
		if err != nil {
			return fmt.Errorf("dpkg-deb failed: %w", err)
		}
		actualArch = strings.TrimSpace(actualArch)
		if actualArch != ws.DebArch {
			message := fmt.Sprintf("Package arch %s != requested %s", actualArch, ws.DebArch)
			return &guard.GuardViolationError{Message: message, Fragment: message}
		}
		if err := ws.Runner.Run(ctx, CommandSpec{
			Name: "dpkg-deb",
			Args: []string{"-x", ws.PayloadPath, debPayload},
		}); err != nil {
			return fmt.Errorf("dpkg-deb -x failed: %w", err)
		}
		ws.PayloadRoot = debPayload
		return nil
	case *descriptor.TarballTreePayload:
		tarPayload := filepath.Join(ws.WorkDir, "tar-payload")
		if err := os.RemoveAll(tarPayload); err != nil {
			return err
		}
		if err := os.MkdirAll(tarPayload, 0o755); err != nil {
			return err
		}
		if err := ws.Runner.Run(ctx, CommandSpec{
			Name: "tar",
			Args: []string{"-xf", ws.PayloadPath, "-C", tarPayload},
		}); err != nil {
			return fmt.Errorf("tar extraction failed: %w", err)
		}
		ws.PayloadRoot = tarPayload
		return nil
	default:
		return fmt.Errorf("Unknown payload kind in descriptor: %s", descriptor.PayloadKind(d.Payload))
	}
}
