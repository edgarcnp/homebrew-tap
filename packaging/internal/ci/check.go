package ci

import (
	"fmt"
	"os"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

// CheckResult is the fast packaging-tool check's report.
type CheckResult struct {
	Checked  []string
	Warnings []string
	Problems []string
}

// CheckAll loads every descriptor, exercises the CI projection, exports the
// schema and checks every cask against its descriptor.
func CheckAll(repo repo.Repo) (CheckResult, error) {
	result := CheckResult{}
	apps := descriptor.ListApps(repo, "")
	if len(apps) == 0 {
		return CheckResult{}, fmt.Errorf("no app descriptors found")
	}
	seen := map[string]bool{}
	for _, app := range apps {
		if seen[app] {
			result.Problems = append(result.Problems, fmt.Sprintf("duplicate app id %s under packaging/apps and packaging/fonts", app))
			continue
		}
		seen[app] = true
		loaded, err := descriptor.LoadDescriptor(repo, app)
		if err != nil {
			return CheckResult{}, err
		}
		result.Checked = append(result.Checked, app)
		caskToken := ""
		switch value := loaded.(type) {
		case *descriptor.FontDescriptor:
			caskToken = value.Cask
		case *descriptor.AppImageDescriptor:
			caskToken = value.Cask
			for _, format := range []string{"env", "output"} {
				for _, line := range descriptor.DescriptorLines(value, format) {
					if _, err := guard.SingleLine(line, "descriptor projection"); err != nil {
						result.Problems = append(result.Problems, fmt.Sprintf("%s: %s", app, err))
					}
				}
			}
			if value.WaylandBackend == "" && value.WaylandOnly {
				result.Warnings = append(result.Warnings, fmt.Sprintf("warning: apps/%s/app.json declares no waylandBackend (auto, gdk, electron or moz)", app))
			}
		}
		caskPath := repo.CaskPath(caskToken)
		data, err := os.ReadFile(caskPath)
		if err != nil {
			if os.IsNotExist(err) {
				result.Problems = append(result.Problems, fmt.Sprintf("missing cask %s", caskPath))
				continue
			}
			return CheckResult{}, err
		}
		for _, problem := range cask.CheckCask(loaded, string(data)) {
			result.Problems = append(result.Problems, fmt.Sprintf("%s: %s", caskToken, problem))
		}
	}
	if _, err := descriptor.MarshalPretty(descriptor.DescriptorJSONSchema()); err != nil {
		return CheckResult{}, err
	}
	return result, nil
}
