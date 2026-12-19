package build

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

// RunQuickSharun invokes quick-sharun with its output captured to the work log.
func RunQuickSharun(ctx context.Context, ws *Workspace, targets []string, env map[string]string) error {
	binary, err := exec.LookPath("quick-sharun")
	if err != nil {
		return fmt.Errorf("quick-sharun is required.\nInstall the Anylinux tools (packaging/scripts/install-anylinux-tools.sh) or add it to PATH.")
	}
	if ws.Runner == nil {
		ws.Runner = &Runner{Stdout: ws.Stdout, Stderr: ws.Stderr}
	}
	logPath := filepath.Join(ws.WorkDir, "quick-sharun.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return err
	}
	additions := map[string]string{}
	for key, value := range env {
		additions[key] = value
	}
	searchPath := filepath.Join(ws.AppDir, "bin")
	configured := additions["LD_LIBRARY_PATH"]
	if configured != "" {
		searchPath += ":" + configured
	}
	if ambient := ws.Options.LDLibraryPath; ambient != "" && ambient != configured {
		searchPath += ":" + ambient
	}
	additions["LD_LIBRARY_PATH"] = searchPath
	stdout := ws.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	output := io.MultiWriter(logFile, stdout)
	runErr := ws.Runner.Run(ctx, CommandSpec{
		Name:   binary,
		Args:   targets,
		Env:    additions,
		Stdout: output,
		Stderr: output,
	})
	closeErr := logFile.Close()
	if runErr != nil {
		if message, attributed := ClassifyQuickSharunFailure(logPath); attributed {
			return &MissingPayloadLibError{Message: "quick-sharun failed", Fragment: message}
		}
		return fmt.Errorf("quick-sharun failed: %w", runErr)
	}
	return closeErr
}

func quickSharunNotes(stderr io.Writer, notes []string) {
	for _, note := range notes {
		fmt.Fprintf(stderr, "[INFO] %s\n", note)
	}
}

func finalizeNotes(stderr io.Writer, notes []string) {
	for _, note := range notes {
		fmt.Fprintf(stderr, "[INFO] %s\n", note)
	}
}

func appImageToolExecutable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0
}

// RunPack packages the finished AppDir, checks the packaged desktop entry and
// runs the smoke gate.
func RunPack(ctx context.Context, ws *Workspace) error {
	d := ws.Descriptor
	stderr := ws.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	if err := NormalizePackagePayloadPermissions(ws.AppDir); err != nil {
		return err
	}
	// quick-sharun exports this default for its own appimagetool call; the
	// pipeline invokes appimagetool separately, so mirror the default here.
	env := map[string]string{
		"APPDIR":                    ws.AppDir,
		"OUTPATH":                   ws.DistDir,
		"OUTNAME":                   ws.PackageName + "-" + ws.PackageVersion + "-" + ws.AppImageArch + ".AppImage",
		"ARCH":                      ws.AppImageArch,
		"VERSION":                   ws.PackageVersion,
		"SQUASHFS_METADATA_SIDECAR": ws.Options.metadataSidecar(),
	}
	if err := os.MkdirAll(ws.DistDir, 0o755); err != nil {
		return err
	}
	if _, err := exec.LookPath("quick-sharun"); err != nil {
		return fmt.Errorf("quick-sharun is required.\nInstall the Anylinux tools (packaging/scripts/install-anylinux-tools.sh) or add it to PATH.")
	}
	appImageTool := ws.Options.AppImageTool
	if !appImageToolExecutable(appImageTool) {
		display := appImageTool
		if display == "" {
			display = "<unset>"
		}
		return fmt.Errorf("APPIMAGETOOL is not executable: %s", display)
	}
	targets, err := CollectTargets(d, ws.AppDir)
	if err != nil {
		return err
	}
	quickEnv, notes := QuickSharunEnv(d, ws.Options.AddHooks)
	quickSharunNotes(stderr, notes)
	for key, value := range quickEnv {
		env[key] = value
	}
	if err := StashHostHelpers(ws.AppDir, ws.WorkDir, d.HostHelpers); err != nil {
		return err
	}
	if err := RunQuickSharun(ctx, ws, targets, env); err != nil {
		if restoreErr := RestoreHostHelpers(ws.AppDir, ws.WorkDir, d.HostHelpers, stderr); restoreErr != nil {
			return fmt.Errorf("%w; additionally failed to restore host helpers: %v", err, restoreErr)
		}
		return err
	}
	if err := RestoreHostHelpers(ws.AppDir, ws.WorkDir, d.HostHelpers, stderr); err != nil {
		return err
	}
	if err := ReconcileSharunSidecars(ws.AppDir, stderr); err != nil {
		return err
	}
	if err := LinkRuntimeTargets(ws.AppDir, d, stderr); err != nil {
		return err
	}
	if err := ShimBundleLibexec(ws.AppDir, stderr); err != nil {
		return err
	}
	appsDir := repo.Repo{Root: ws.RepoRoot}.AppsDir()
	notes, err = FinalizeAppEmbedded(d, ws.AppDir, appsDir)
	if err != nil {
		return err
	}
	finalizeNotes(stderr, notes)
	if err := LinkAppDirEntries(ws.AppDir, d, stderr); err != nil {
		return err
	}
	if ws.Runner == nil {
		ws.Runner = &Runner{Stdout: ws.Stdout, Stderr: ws.Stderr}
	}
	outputFile := filepath.Join(ws.DistDir, env["OUTNAME"])
	if err := os.Remove(outputFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_ = os.Remove(outputFile)
		}
	}()
	if err := ws.Runner.Run(ctx, CommandSpec{Name: appImageTool, Env: env}); err != nil {
		return fmt.Errorf("appimagetool failed: %w", err)
	}
	info, err := os.Stat(outputFile)
	if err != nil || !info.Mode().IsRegular() {
		return &ArtifactMissingError{
			Message:  "Missing AppImage output: " + outputFile,
			Fragment: "the build produced no AppImage at " + outputFile,
		}
	}
	if err := os.Chmod(outputFile, 0o755); err != nil {
		return err
	}
	if err := AssertPackagedDesktop(ctx, ws.Runner, outputFile, ws.LauncherName); err != nil {
		return err
	}
	launchArgs := []string{}
	backend := d.WaylandBackend
	if backend == "" {
		backend = "auto"
	}
	if backend == "electron" {
		launchArgs = append(launchArgs, "--no-sandbox")
	}
	display := "wayland"
	if !d.WaylandOnly {
		display = "xvfb"
	}
	ignoreDefunct := []string{}
	if d.Smoke != nil {
		ignoreDefunct = d.Smoke.IgnoreDefunct
	}
	if err := SmokeTestAppImage(ctx, outputFile, launchArgs, display, ignoreDefunct, ws.Options.Smoke, stderr); err != nil {
		return err
	}
	succeeded = true
	fmt.Fprintf(stderr, "[INFO] Built AppImage: %s\n", outputFile)
	return nil
}
