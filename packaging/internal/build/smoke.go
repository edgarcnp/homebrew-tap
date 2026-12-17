package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

var loaderErrorPattern = regexp.MustCompile("symbol lookup error|undefined symbol|error while loading shared libraries|cannot open shared object|Cannot mount AppImage|AppRun not found|Failed to execute dwarfsextract")

func parseSmokeSeconds(envName string, fallback int) int {
	value := os.Getenv(envName)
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

func procStatFields(pid int) (state string, ppid int, ok bool) {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return "", 0, false
	}
	line := string(data)
	index := strings.LastIndex(line, ") ")
	if index < 0 {
		return "", 0, false
	}
	fields := strings.Fields(line[index+2:])
	if len(fields) < 2 {
		return "", 0, false
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", 0, false
	}
	return fields[0], parent, true
}

func smokeProcessRunning(pid int) bool {
	state, _, ok := procStatFields(pid)
	return ok && state != "Z"
}

func smokeDefunctDescendants(root int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	stateOf := map[int]string{}
	parentOf := map[int]int{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		state, ppid, ok := procStatFields(pid)
		if !ok {
			continue
		}
		stateOf[pid] = state
		parentOf[pid] = ppid
	}
	found := []int{}
	for candidate, state := range stateOf {
		if state != "Z" {
			continue
		}
		node, exists := parentOf[candidate]
		depth := 0
		for exists && node != 0 && depth < 128 {
			if node == root {
				found = append(found, candidate)
				break
			}
			node, exists = parentOf[node]
			depth++
		}
	}
	sort.Ints(found)
	return found
}

func smokeDefunctIgnored(pid int, ignored []string) bool {
	if len(ignored) == 0 {
		return false
	}
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
	if err != nil {
		return false
	}
	name := strings.TrimRight(string(data), "\n")
	for _, candidate := range ignored {
		if name == candidate {
			return true
		}
	}
	return false
}

type smokeCompositor struct {
	cmd        *exec.Cmd
	runtimeDir string
	logFile    *os.File
	logPath    string
}

func (c *smokeCompositor) stop() {
	if c == nil {
		return
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	}
	if c.logFile != nil {
		_ = c.logFile.Close()
		c.logFile = nil
	}
	if c.runtimeDir != "" {
		_ = os.RemoveAll(c.runtimeDir)
		c.runtimeDir = ""
	}
}

const smokeOutputLimit = 1 << 20

type limitedWriter struct {
	writer    io.Writer
	remaining int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	original := len(p)
	if w.remaining <= 0 {
		return original, nil
	}
	if len(p) > w.remaining {
		p = p[:w.remaining]
	}
	written, err := w.writer.Write(p)
	w.remaining -= written
	if err != nil {
		return written, err
	}
	if written < len(p) {
		return written, io.ErrShortWrite
	}
	return original, nil
}

func startSmokeCompositor(ctx context.Context, stderr io.Writer) (*smokeCompositor, string, error) {
	if _, err := exec.LookPath("weston"); err != nil {
		return nil, "", &guard.GuardViolationError{
			Message:  "The smoke test needs weston.\nInstall it on the host, or build with the image from packaging/builder/Dockerfile.",
			Fragment: "smoke test: weston is missing",
		}
	}
	runtimeDir, err := os.MkdirTemp("", "tapbuild-smoke.")
	if err != nil {
		return nil, "", fmt.Errorf("mktemp failed for the smoke compositor: %w", err)
	}
	socketName := "wayland-tb-smoke"
	displayPath := filepath.Join(runtimeDir, socketName)
	logPath := filepath.Join(runtimeDir, "weston.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		_ = os.RemoveAll(runtimeDir)
		return nil, "", err
	}
	cmd := exec.Command("weston",
		"--no-config",
		"--backend=headless-backend.so",
		"--socket="+socketName,
		"--width=1280", "--height=800", "--idle-time=0",
	)
	cmd.Env = mergedEnv(os.Environ(), map[string]string{"XDG_RUNTIME_DIR": runtimeDir})
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		_ = os.RemoveAll(runtimeDir)
		return nil, "", &guard.GuardViolationError{
			Message:  "weston did not expose a Wayland socket for the smoke test",
			Fragment: "smoke test: weston exposed no Wayland socket",
		}
	}
	compositor := &smokeCompositor{cmd: cmd, runtimeDir: runtimeDir, logFile: logFile, logPath: logPath}
	for attempt := 0; attempt < 150; attempt++ {
		if info, err := os.Stat(displayPath); err == nil && info.Mode()&os.ModeSocket != 0 {
			return compositor, displayPath, nil
		}
		if !smokeProcessRunning(cmd.Process.Pid) {
			break
		}
		select {
		case <-ctx.Done():
			compositor.stop()
			return nil, "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	if compositor.cmd != nil && compositor.cmd.Process != nil {
		_ = compositor.cmd.Process.Kill()
		_ = compositor.cmd.Wait()
		compositor.cmd = nil
	}
	if compositor.logFile != nil {
		_ = compositor.logFile.Close()
		compositor.logFile = nil
	}
	if data, err := os.ReadFile(logPath); err == nil && len(data) > 0 && stderr != nil {
		_, _ = stderr.Write(data)
	}
	compositor.stop()
	return nil, "", &guard.GuardViolationError{
		Message:  "weston did not expose a Wayland socket for the smoke test",
		Fragment: "smoke test: weston exposed no Wayland socket",
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}

// SmokeTestAppImage runs the built AppImage headless and checks for loader and
// unreaped-child failures.
func SmokeTestAppImage(ctx context.Context, appImage string, launchArgs []string, display string, ignoreDefunct []string, stderr io.Writer) error {
	if stderr == nil {
		stderr = os.Stderr
	}
	info, err := os.Stat(appImage)
	if err != nil || !info.Mode().IsRegular() {
		return &ArtifactMissingError{
			Message:  "Smoke test: missing AppImage: " + appImage,
			Fragment: "smoke test: missing AppImage",
		}
	}
	if info.Mode().Perm()&0o111 == 0 {
		return &ArtifactMissingError{
			Message:  "Smoke test: AppImage is not executable: " + appImage,
			Fragment: "smoke test: AppImage is not executable",
		}
	}
	timeoutSeconds := parseSmokeSeconds("SMOKE_TIMEOUT", 20)
	defunctSeconds := parseSmokeSeconds("SMOKE_DEFUNCT_SECONDS", 3)
	fmt.Fprintf(stderr, "[INFO] Smoke testing: %s\n", appImage)

	outputFile, err := os.CreateTemp("", "tapbuild-smoke.")
	if err != nil {
		return fmt.Errorf("mktemp failed for the smoke output: %w", err)
	}
	outputPath := outputFile.Name()
	defer os.Remove(outputPath)

	envAdditions := map[string]string{"APPIMAGE_EXTRACT_AND_RUN": "1"}
	var cmd *exec.Cmd
	timeoutValue := strconv.Itoa(timeoutSeconds)
	switch display {
	case "wayland":
		compositor, displayPath, err := startSmokeCompositor(ctx, stderr)
		if err != nil {
			_ = outputFile.Close()
			return err
		}
		defer compositor.stop()
		envAdditions["WAYLAND_DISPLAY"] = displayPath
		cmd = exec.CommandContext(ctx, "timeout", "-k", "5", timeoutValue, appImage)
		cmd.Args = append(cmd.Args, launchArgs...)
	case "xvfb":
		if _, err := exec.LookPath("xvfb-run"); err != nil {
			_ = outputFile.Close()
			return fmt.Errorf("The smoke test needs xvfb-run for an X11-only app.")
		}
		args := append([]string{"-a", "timeout", "-k", "5", timeoutValue, appImage}, launchArgs...)
		cmd = exec.CommandContext(ctx, "xvfb-run", args...)
	default:
		_ = outputFile.Close()
		return fmt.Errorf("SMOKE_DISPLAY must be wayland or xvfb: %s", display)
	}
	cmd.Env = mergedEnv(os.Environ(), envAdditions)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	outputWriter := &limitedWriter{writer: outputFile, remaining: smokeOutputLimit}
	cmd.Stdout = outputWriter
	cmd.Stderr = outputWriter
	if err := cmd.Start(); err != nil {
		_ = outputFile.Close()
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var waitErr error

	firstSeen := map[int]int{}
	elapsed := 0
	stuck := 0
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	finished := false
	for !finished && stuck == 0 {
		select {
		case err := <-done:
			waitErr = err
			finished = true
		case <-ticker.C:
			elapsed++
			for _, pid := range smokeDefunctDescendants(cmd.Process.Pid) {
				if smokeDefunctIgnored(pid, ignoreDefunct) {
					continue
				}
				since, seen := firstSeen[pid]
				if !seen {
					since = elapsed
					firstSeen[pid] = elapsed
				}
				if elapsed-since >= defunctSeconds {
					stuck = pid
					break
				}
			}
		case <-ctx.Done():
			killProcessGroup(cmd)
			<-done
			_ = outputFile.Close()
			return ctx.Err()
		}
	}
	if stuck != 0 {
		killProcessGroup(cmd)
		if !finished {
			<-done
		}
	}
	_ = outputFile.Close()
	outputBytes, _ := os.ReadFile(outputPath)
	output := string(outputBytes)

	if stuck != 0 {
		return &SmokeFailedError{
			Message: fmt.Sprintf("Smoke test failed: %s kept pid %d defunct for %ds or more, so its parent is waiting on a process that already exited\n%s",
				appImage, stuck, defunctSeconds, output),
			Fragment: "smoke test: unreaped child",
		}
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		allowed := errors.As(waitErr, &exitErr) && (exitErr.ExitCode() == 124 || exitErr.ExitCode() == 137)
		if !allowed {
			return &SmokeFailedError{
				Message:  fmt.Sprintf("Smoke test failed: %s exited with %v\n%s", appImage, waitErr, output),
				Fragment: "smoke test: nonzero exit",
			}
		}
	}
	if loaderErrorPattern.MatchString(output) {
		return &SmokeFailedError{
			Message:  fmt.Sprintf("Smoke test failed: loader errors in %s\n%s", appImage, output),
			Fragment: "smoke test: loader errors",
		}
	}
	fmt.Fprintf(stderr, "[INFO] Smoke test passed: %s\n", appImage)
	return nil
}
