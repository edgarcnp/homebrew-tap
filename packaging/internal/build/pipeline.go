package build

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/artifact"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

// Resolver resolves the app artifact into the work directory.
type Resolver interface {
	Resolve(ctx context.Context, art descriptor.Artifact, request artifact.ResolveRequest) (artifact.ResolveOutcome, error)
}

// DefaultResolver resolves through the artifact package's real client.
type DefaultResolver struct{}

// Resolve runs the artifact resolver.
func (DefaultResolver) Resolve(ctx context.Context, art descriptor.Artifact, request artifact.ResolveRequest) (artifact.ResolveOutcome, error) {
	return artifact.ResolveWith(artifact.NewClient(), art, request)
}

func workspaceStderr(ws *Workspace) io.Writer {
	if ws.Stderr != nil {
		return ws.Stderr
	}
	return os.Stderr
}

// ResolvePayload resolves the requested version and pins the payload path.
func ResolvePayload(ctx context.Context, ws *Workspace, resolver Resolver) error {
	if resolver == nil {
		resolver = DefaultResolver{}
	}
	packageVersion := ws.Options.PackageVersion
	requestedEnv := ws.Options.RequestedVersion
	requestedVersion := packageVersion
	if requestedVersion == "" {
		requestedVersion = requestedEnv
	}
	if requestedVersion == "" {
		return fmt.Errorf("PACKAGE_VERSION or REQUESTED_VERSION must name the version to resolve")
	}
	if packageVersion != "" && requestedEnv != "" && packageVersion != requestedEnv {
		return fmt.Errorf("PACKAGE_VERSION %s != REQUESTED_VERSION %s", packageVersion, requestedEnv)
	}
	stderr := workspaceStderr(ws)
	fmt.Fprintf(stderr, "[INFO] Resolving %s for %s\n", ws.AppID, ws.DebArch)
	token := ws.Options.GitHubToken
	if token == "" {
		token = ws.Options.GHToken
	}
	request := artifact.ResolveRequest{
		Architecture:     ws.Architecture,
		RequestedVersion: requestedVersion,
		OutputDir:        ws.WorkDir,
		MetadataPath:     ws.MetadataPath,
		Token:            token,
		RepoRoot:         ws.RepoRoot,
	}
	outcome, err := resolver.Resolve(ctx, ws.Descriptor.Artifact, request)
	if err != nil {
		return err
	}
	if outcome.Status == artifact.StatusNotReady {
		return &artifact.NotReadyError{Message: outcome.Detail}
	}
	resolvedVersion := outcome.Metadata.Version
	if resolvedVersion != requestedVersion {
		return fmt.Errorf("Resolved version %s != requested %s", resolvedVersion, requestedVersion)
	}
	if err := ValidatePackageVersion(resolvedVersion); err != nil {
		return err
	}
	ws.PackageVersion = resolvedVersion
	if outcome.Metadata.Path != nil {
		ws.PayloadPath = *outcome.Metadata.Path
	} else {
		ws.PayloadPath = ws.MetadataPath
	}
	fmt.Fprintf(stderr, "[INFO] Resolved version %s\n", resolvedVersion)
	return nil
}

// Build loads one app descriptor and runs the build pipeline.
func Build(ctx context.Context, repo repo.Repo, app string, stdout, stderr io.Writer, options Options) error {
	d, err := descriptor.LoadAppImageDescriptor(repo, app)
	if err != nil {
		return err
	}
	return BuildApp(ctx, repo, d, stdout, stderr, nil, options)
}

// BuildApp initializes the workspace for a descriptor and builds it.
func BuildApp(ctx context.Context, repo repo.Repo, d *descriptor.AppImageDescriptor, stdout, stderr io.Writer, resolver Resolver, options Options) error {
	ws, err := InitWorkspace(repo, d, stdout, stderr, options)
	if err != nil {
		return err
	}
	defer ws.Close()
	return BuildWorkspace(ctx, repo, ws, resolver)
}

// BuildWorkspace runs every build stage in order against an initialized workspace.
func BuildWorkspace(ctx context.Context, repo repo.Repo, ws *Workspace, resolver Resolver) error {
	stderr := workspaceStderr(ws)
	if err := ResolvePayload(ctx, ws, resolver); err != nil {
		return err
	}
	// Resolver tokens are never passed to child processes: Runner and the
	// smoke gate both filter GH_TOKEN and GITHUB_TOKEN from child environments.
	if err := ExtractPayload(ctx, ws); err != nil {
		return err
	}
	if err := StagePayload(ctx, ws); err != nil {
		return err
	}
	report, err := NeutralizeUpdater(ws.Descriptor, ws.AppDir)
	if err != nil {
		return err
	}
	LogNeutralizeReport(ws.Descriptor, ws.AppDir, report, stderr)
	appsDir := repo.AppsDir()
	desktopName := ws.LauncherName + ".desktop"
	rootDesktop := filepath.Join(ws.AppDir, desktopName)
	if err := WriteDesktopEntry(ws.Descriptor, ws.PackageVersion, appsDir, rootDesktop); err != nil {
		return err
	}
	if err := copyPath(rootDesktop, filepath.Join(ws.AppDir, "share", "applications", desktopName), ws.AppDir); err != nil {
		return err
	}
	if err := InstallIcon(ws); err != nil {
		return err
	}
	return RunPack(ctx, ws)
}
