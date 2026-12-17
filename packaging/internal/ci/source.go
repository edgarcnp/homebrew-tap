package ci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// GitChecker reports whether an upstream GitHub repository is reachable.
type GitChecker func(ctx context.Context, repository string) (bool, error)

// SelectSource picks the upstream repository when reachable, otherwise the
// owner's fork of the same repository.
func SelectSource(ctx context.Context, sourceRepo, sourceOwner string, check GitChecker) (string, error) {
	if sourceRepo == "" {
		return "", fmt.Errorf("sourceRepo is empty")
	}
	if sourceOwner == "" {
		return "", fmt.Errorf("sourceOwner is empty")
	}
	if check == nil {
		check = defaultGitChecker
	}
	reachable, err := check(ctx, sourceRepo)
	if err != nil {
		return "", err
	}
	if reachable {
		return sourceRepo, nil
	}
	parts := strings.SplitN(sourceRepo, "/", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", fmt.Errorf("invalid sourceRepo: %s", sourceRepo)
	}
	return sourceOwner + "/" + parts[1], nil
}

func defaultGitChecker(ctx context.Context, repository string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--exit-code", "https://github.com/"+repository+".git", "HEAD")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return false, nil
	}
	return false, fmt.Errorf("git ls-remote failed: %w", err)
}
