package ci

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
)

var (
	builderPinRefPattern    = regexp.MustCompile("\"image\": \"[^\"]+\"")
	builderPinOwnerPattern  = regexp.MustCompile("\"image\": \"ghcr\\.io/([^/\"]+)/[a-z0-9][a-z0-9-]*:")
	builderPinnedRefPattern = regexp.MustCompile("^(.+):([^:@]+)@sha256:([0-9a-f]{64})$")
)

// PinBuilderImage rewrites the builder image ref in pinsFile after validating
// it against owner (or the owner already pinned in the file).
func PinBuilderImage(pinsFile, imageRef, owner string) error {
	info, err := os.Stat(pinsFile)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("no such pins file: %s", pinsFile)
	}
	data, err := os.ReadFile(pinsFile)
	if err != nil {
		return err
	}
	matches := builderPinRefPattern.FindAllIndex(data, -1)
	if len(matches) != 1 {
		return fmt.Errorf("expected exactly one image reference in %s, found %d", pinsFile, len(matches))
	}
	var pinsDocument map[string]any
	if err := json.Unmarshal(data, &pinsDocument); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", pinsFile, err)
	}
	if _, ok := pinsDocument["image"].(string); !ok {
		return fmt.Errorf("%s must have a string image field", pinsFile)
	}
	if owner == "" {
		if existing := builderPinOwnerPattern.FindSubmatch(data); existing != nil {
			owner = string(existing[1])
		}
	}
	owner = strings.ToLower(owner)
	if owner == "" {
		return fmt.Errorf("cannot determine the builder image owner from %s", pinsFile)
	}
	match := builderImagePattern.FindStringSubmatch(imageRef)
	if match == nil || match[1] != owner {
		return fmt.Errorf("image ref is not a pinned tapbuild-base reference: %s", imageRef)
	}
	replacement := []byte("\"image\": \"" + imageRef + "\"")
	updated := make([]byte, 0, len(data)+len(replacement))
	updated = append(updated, data[:matches[0][0]]...)
	updated = append(updated, replacement...)
	updated = append(updated, data[matches[0][1]:]...)
	return atomicfile.Write(pinsFile, updated, info.Mode().Perm())
}

// VerifyBuilderImage holds the pushed builder image to its labels and sha tag.
func VerifyBuilderImage(ctx context.Context, docker, pinnedRef, shaRef, commit, sourceURL string) error {
	if docker == "" {
		docker = "docker"
	}
	match := builderPinnedRefPattern.FindStringSubmatch(pinnedRef)
	if match == nil {
		return fmt.Errorf("not a pinned image reference: %s", pinnedRef)
	}
	if !builderImagePattern.MatchString(pinnedRef) {
		return fmt.Errorf("not a tapbuild-base builder image reference: %s", pinnedRef)
	}
	name := match[1]
	version := match[2]
	digest := "sha256:" + match[3]
	if !strings.HasPrefix(shaRef, name+":sha-") {
		return fmt.Errorf("sha tag does not belong to %s: %s", name, shaRef)
	}
	shortCommit := commit
	if len(shortCommit) > 7 {
		shortCommit = shortCommit[:7]
	}
	if shaRef != name+":sha-"+shortCommit {
		return fmt.Errorf("sha tag %s does not name commit %s", shaRef, shortCommit)
	}
	if _, err := dockerOutput(ctx, docker, "pull", pinnedRef); err != nil {
		return err
	}
	revision, err := dockerOutput(ctx, docker, "inspect", "--format", "{{index .Config.Labels \"org.opencontainers.image.revision\"}}", pinnedRef)
	if err != nil {
		return err
	}
	imageVersion, err := dockerOutput(ctx, docker, "inspect", "--format", "{{index .Config.Labels \"org.opencontainers.image.version\"}}", pinnedRef)
	if err != nil {
		return err
	}
	imageSource, err := dockerOutput(ctx, docker, "inspect", "--format", "{{index .Config.Labels \"org.opencontainers.image.source\"}}", pinnedRef)
	if err != nil {
		return err
	}
	if revision != commit {
		return fmt.Errorf("%s was built from %s, not %s", pinnedRef, revision, commit)
	}
	if imageVersion != version {
		return fmt.Errorf("%s declares version %s, and this tag is %s", pinnedRef, imageVersion, version)
	}
	if imageSource != sourceURL {
		return fmt.Errorf("%s declares source %s, not %s", pinnedRef, imageSource, sourceURL)
	}
	if _, err := dockerOutput(ctx, docker, "pull", shaRef); err != nil {
		return err
	}
	shaDigest, err := dockerOutput(ctx, docker, "inspect", "--format", "{{index .RepoDigests 0}}", shaRef)
	if err != nil {
		return err
	}
	wantDigest := name + "@" + digest
	if shaDigest != wantDigest {
		return fmt.Errorf("%s resolves to %s, not %s", shaRef, shaDigest, wantDigest)
	}
	return nil
}

func dockerOutput(ctx context.Context, docker string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, docker, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return "", fmt.Errorf("%s %s: %w: %s", docker, args[0], err, detail)
		}
		return "", fmt.Errorf("%s %s: %w", docker, args[0], err)
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}
