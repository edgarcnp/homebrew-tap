package ci

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

// PlanAppsResult is the app list the build workflow fans out over.
type PlanAppsResult struct {
	Apps    []string
	All     bool
	Message string
}

// OutputLines renders the GitHub output projection.
func (r PlanAppsResult) OutputLines() []string {
	apps := r.Apps
	if apps == nil {
		apps = []string{}
	}
	encoded, _ := json.Marshal(apps)
	return []string{"apps=" + string(encoded)}
}

// PlanApps resolves the requested app name to the build matrix's app list.
func PlanApps(repo repo.Repo, requested string) (PlanAppsResult, error) {
	if requested == "" {
		return PlanAppsResult{}, fmt.Errorf("no app requested")
	}
	all := descriptor.ListApps(repo, "appimage")
	if requested == "all" {
		return PlanAppsResult{
			Apps:    all,
			All:     true,
			Message: "building all apps: " + strings.Join(all, ", "),
		}, nil
	}
	resolved := descriptor.ResolveApp(repo, requested)
	if resolved == nil {
		if guard.AppID.MatchString(requested) {
			return PlanAppsResult{}, failure("UNKNOWN_APP", 1, "no app matches %s; see the run log", requested)
		}
		return PlanAppsResult{}, fmt.Errorf("unknown app '%s'", requested)
	}
	for _, app := range all {
		if app == *resolved {
			return PlanAppsResult{Apps: []string{*resolved}}, nil
		}
	}
	return PlanAppsResult{}, failure("DESCRIPTOR_INVALID", 1, "%s is not an AppImage app; there is nothing to build", *resolved)
}
