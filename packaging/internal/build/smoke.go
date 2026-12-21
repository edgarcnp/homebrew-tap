package build

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

var loaderErrorPattern = regexp.MustCompile("symbol lookup error|undefined symbol|error while loading shared libraries|cannot open shared object|Cannot mount AppImage|AppRun not found|Failed to execute dwarfsextract")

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
		killProcessGroup(c.cmd)
		_ = c.cmd.Wait()
		c.cmd = nil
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
const smokeTailLimit = 64 * 1024
const smokeScanTailLimit = 128

type byteRing struct {
	buf  []byte
	pos  int
	full bool
}

func (r *byteRing) write(p []byte) {
	if len(p) == 0 {
		return
	}
	if !r.full {
		r.buf = append(r.buf, p...)
		if len(r.buf) >= smokeTailLimit {
			if len(r.buf) > smokeTailLimit {
				r.buf = append([]byte(nil), r.buf[len(r.buf)-smokeTailLimit:]...)
			}
			r.full = true
			r.pos = 0
		}
		return
	}
	for len(p) > 0 {
		written := copy(r.buf[r.pos:], p)
		p = p[written:]
		r.pos = (r.pos + written) % len(r.buf)
	}
}

func (r *byteRing) bytes() []byte {
	if !r.full {
		return r.buf
	}
	out := make([]byte, 0, len(r.buf))
	out = append(out, r.buf[r.pos:]...)
	out = append(out, r.buf[:r.pos]...)
	return out
}

type limitedWriter struct {
	writer     io.Writer
	remaining  int
	overflow   bool
	loaderSeen bool
	loaderLine string
	scanTail   []byte
	tail       byteRing
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	original := len(p)
	if !w.loaderSeen && len(p) > 0 {
		combined := slices.Concat(w.scanTail, p)
		if loc := loaderErrorPattern.FindIndex(combined); loc != nil {
			w.loaderSeen = true
			start := bytes.LastIndexByte(combined[:loc[0]], '\n') + 1
			end := loc[1]
			if newline := bytes.IndexByte(combined[end:], '\n'); newline >= 0 {
				end += newline
			} else {
				end = len(combined)
			}
			line := strings.TrimRight(string(combined[start:end]), "\r")
			if len(line) > 512 {
				line = line[:512]
			}
			w.loaderLine = line
		}
		if len(combined) > smokeScanTailLimit {
			w.scanTail = append(w.scanTail[:0], combined[len(combined)-smokeScanTailLimit:]...)
		} else {
			w.scanTail = append(w.scanTail[:0], combined...)
		}
	}
	w.tail.write(p)
	if w.remaining <= 0 {
		w.overflow = true
		return original, nil
	}
	chunk := p
	if len(chunk) > w.remaining {
		chunk = chunk[:w.remaining]
		w.overflow = true
	}
	written, err := w.writer.Write(chunk)
	w.remaining -= written
	if err != nil {
		return written, err
	}
	if written < len(chunk) {
		return written, io.ErrShortWrite
	}
	return original, nil
}

func smokeEnvironment(environ []string, additions map[string]string, unset ...string) []string {
	blocked := make(map[string]bool, len(unset))
	for _, key := range unset {
		blocked[key] = true
	}
	filtered := make([]string, 0, len(environ))
	for _, entry := range guard.TokenFreeEnv(environ) {
		key := entry
		if index := strings.IndexByte(entry, '='); index >= 0 {
			key = entry[:index]
		}
		if blocked[key] {
			continue
		}
		filtered = append(filtered, entry)
	}
	return mergedEnv(filtered, additions)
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
	cmd := exec.CommandContext(ctx, "weston",
		"--no-config",
		"--backend=headless-backend.so",
		"--socket="+socketName,
		"--width=1280", "--height=800", "--idle-time=0",
	)
	cmd.Env = smokeEnvironment(os.Environ(), map[string]string{"XDG_RUNTIME_DIR": runtimeDir}, "WAYLAND_DISPLAY", "WAYLAND_SOCKET")
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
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
		killProcessGroup(compositor.cmd)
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
func SmokeTestAppImage(ctx context.Context, appImage string, launchArgs []string, display string, ignoreDefunct []string, options SmokeOptions, stderr io.Writer) error {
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
	options = options.withDefaults()
	timeoutSeconds := options.TimeoutSeconds
	defunctSeconds := options.DefunctSeconds
	fmt.Fprintf(stderr, "[INFO] Smoke testing: %s\n", appImage)

	outputFile, err := os.CreateTemp("", "tapbuild-smoke.")
	if err != nil {
		return fmt.Errorf("mktemp failed for the smoke output: %w", err)
	}
	outputPath := outputFile.Name()
	defer os.Remove(outputPath)

	// The app gets its own HOME and runtime directory, both owned by the user
	// running the gate. Firefox refuses to start as root when $HOME or
	// $XDG_RUNTIME_DIR belongs to another uid (a CI container runs the build as
	// root while /github/home belongs to the runner), and no smoke run should
	// read or write the caller's home.
	homeDir, err := os.MkdirTemp("", "tapbuild-smoke-home.")
	if err != nil {
		_ = outputFile.Close()
		return fmt.Errorf("mktemp failed for the smoke home: %w", err)
	}
	defer os.RemoveAll(homeDir)

	envAdditions := map[string]string{
		"APPIMAGE_EXTRACT_AND_RUN": "1",
		"HOME":                     homeDir,
	}
	var cmd *exec.Cmd
	var env []string
	switch display {
	case "wayland":
		compositor, displayPath, err := startSmokeCompositor(ctx, stderr)
		if err != nil {
			_ = outputFile.Close()
			return err
		}
		defer compositor.stop()
		envAdditions["WAYLAND_DISPLAY"] = displayPath
		envAdditions["XDG_RUNTIME_DIR"] = filepath.Dir(displayPath)
		env = smokeEnvironment(os.Environ(), envAdditions, "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "XAUTHORITY")
		cmd = exec.CommandContext(ctx, appImage, launchArgs...)
	case "xvfb":
		if _, err := exec.LookPath("xvfb-run"); err != nil {
			_ = outputFile.Close()
			return fmt.Errorf("The smoke test needs xvfb-run for an X11-only app.")
		}
		envAdditions["XDG_RUNTIME_DIR"] = homeDir
		env = smokeEnvironment(os.Environ(), envAdditions, "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "XAUTHORITY")
		args := append([]string{"-a", appImage}, launchArgs...)
		cmd = exec.CommandContext(ctx, "xvfb-run", args...)
	default:
		_ = outputFile.Close()
		return fmt.Errorf("SMOKE_DISPLAY must be wayland or xvfb: %s", display)
	}
	cmd.Env = env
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
	timedOut := false
	finished := false
	timeoutTimer := time.NewTimer(time.Duration(timeoutSeconds) * time.Second)
	defer timeoutTimer.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for !finished && stuck == 0 {
		select {
		case err := <-done:
			waitErr = err
			finished = true
		case <-timeoutTimer.C:
			select {
			case err := <-done:
				waitErr = err
				finished = true
			default:
				timedOut = true
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
				grace := time.NewTimer(5 * time.Second)
				select {
				case waitErr = <-done:
					finished = true
				case <-grace.C:
					killProcessGroup(cmd)
					waitErr = <-done
					finished = true
				case <-ctx.Done():
					grace.Stop()
					killProcessGroup(cmd)
					<-done
					_ = outputFile.Close()
					return ctx.Err()
				}
				grace.Stop()
			}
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
	if outputWriter.overflow {
		output += "\n[output truncated]\n" + string(outputWriter.tail.bytes())
	}
	if outputWriter.loaderSeen && outputWriter.loaderLine != "" && !strings.Contains(output, outputWriter.loaderLine) {
		output += "\n" + outputWriter.loaderLine
	}

	if stuck != 0 {
		return &SmokeFailedError{
			Message: fmt.Sprintf("Smoke test failed: %s kept pid %d defunct for %ds or more, so its parent is waiting on a process that already exited\n%s",
				appImage, stuck, defunctSeconds, output),
			Fragment: "smoke test: unreaped child",
		}
	}
	if waitErr != nil && !timedOut {
		return &SmokeFailedError{
			Message:  fmt.Sprintf("Smoke test failed: %s exited with %v\n%s", appImage, waitErr, output),
			Fragment: "smoke test: nonzero exit",
		}
	}
	if outputWriter.loaderSeen || loaderErrorPattern.MatchString(output) {
		return &SmokeFailedError{
			Message:  fmt.Sprintf("Smoke test failed: loader errors in %s\n%s", appImage, output),
			Fragment: "smoke test: loader errors",
		}
	}
	fmt.Fprintf(stderr, "[INFO] Smoke test passed: %s\n", appImage)
	return nil
}
