package descriptor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/repo"
)

func decodeJSONFile(path string) (any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return orderedjson.ParseOrderedJSON(data)
}

func requireFile(root, relative, label string) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)
	full := filepath.Clean(filepath.Join(rootAbs, relative))
	if full != rootAbs && !strings.HasPrefix(full, rootAbs+string(filepath.Separator)) {
		return "", failf("%s must stay inside %s: %s", label, rootAbs, relative)
	}
	resolved, err := guard.Inside(full, rootAbs, label)
	if err != nil {
		return "", failf("%v", err)
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		return "", failf("%s does not exist: %s", label, relative)
	}
	if !info.Mode().IsRegular() {
		return "", failf("%s is not a file: %s", label, relative)
	}
	return resolved, nil
}

func verifyReferencedFiles(descriptor Descriptor, repo repo.Repo) error {
	app, ok := descriptor.(*AppImageDescriptor)
	if !ok || app == nil {
		return nil
	}
	appDir := repo.AppDir(app.ID)
	label := "apps/" + app.ID + "/app.json"
	templatePath, err := requireFile(appDir, app.DesktopTemplate, label+".desktopTemplate")
	if err != nil {
		return err
	}
	templateData, err := os.ReadFile(templatePath)
	if err != nil {
		return failf("%s.desktopTemplate is not readable: %v", label, err)
	}
	app.desktopTemplateText = string(templateData)
	if app.Icon.Base == "app" {
		if _, err := requireFile(appDir, app.Icon.Source, label+".icon.source"); err != nil {
			return err
		}
	}
	if app.Updater.Hook != "" {
		if _, err := requireFile(appDir, app.Updater.Hook, label+".updater.hook"); err != nil {
			return err
		}
	}
	for index, file := range app.ExtraFiles {
		if _, err := requireFile(appDir, file.Source, fmt.Sprintf("%s.extraFiles[%d].source", label, index)); err != nil {
			return err
		}
	}
	if artifact, ok := app.Artifact.(*MozillaReleaseArtifact); ok && artifact != nil {
		if _, err := requireFile(repo.Root, artifact.KeyPath, label+".artifact.keyPath"); err != nil {
			return err
		}
	}
	return nil
}

func locate(repo repo.Repo, app string) (string, string, bool) {
	for _, root := range []string{"apps", "fonts"} {
		path := repo.DescriptorPath(app, root)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return root, path, true
		}
	}
	return "", "", false
}

// LoadDescriptor loads and validates one app descriptor from the repo.
func LoadDescriptor(repo repo.Repo, app string) (Descriptor, error) {
	if !guard.AppID.MatchString(app) {
		return nil, failf("Invalid app name: %s", app)
	}
	root, file, found := locate(repo, app)
	if !found {
		return nil, failf("Unknown app \"%s\" (no packaging/apps or packaging/fonts entry)", app)
	}
	otherRoot := "fonts"
	if root == "fonts" {
		otherRoot = "apps"
	}
	if info, statErr := os.Stat(repo.DescriptorPath(app, otherRoot)); statErr == nil && !info.IsDir() {
		return nil, failf("Duplicate app id %s under packaging/apps and packaging/fonts", app)
	}
	raw, err := decodeJSONFile(file)
	if err != nil {
		return nil, failf("%s is not valid JSON: %v", file, err)
	}
	descriptor, err := ValidateDescriptor(raw, app, root)
	if err != nil {
		return nil, err
	}
	if err := verifyReferencedFiles(descriptor, repo); err != nil {
		return nil, asDescriptorError(err)
	}
	return descriptor, nil
}

// LoadAppImageDescriptor loads a descriptor and requires the AppImage kind.
func LoadAppImageDescriptor(repo repo.Repo, app string) (*AppImageDescriptor, error) {
	descriptor, err := LoadDescriptor(repo, app)
	if err != nil {
		return nil, err
	}
	appImage, ok := descriptor.(*AppImageDescriptor)
	if !ok || appImage == nil {
		return nil, failf("%s is a %s app: it has no AppImage build", app, descriptor.DescriptorKind())
	}
	return appImage, nil
}

// ListApps lists app ids, optionally filtered by kind.
func ListApps(repo repo.Repo, kind string) []string {
	var apps []string
	for _, entry := range []struct {
		root string
		dir  string
		kind string
	}{
		{"apps", repo.AppsDir(), "appimage"},
		{"fonts", repo.FontsDir(), "font"},
	} {
		if kind != "" && kind != entry.kind {
			continue
		}
		entries, err := os.ReadDir(entry.dir)
		if err != nil {
			continue
		}
		for _, item := range entries {
			if !item.IsDir() || !guard.AppID.MatchString(item.Name()) {
				continue
			}
			descriptorPath := repo.DescriptorPath(item.Name(), entry.root)
			if info, err := os.Stat(descriptorPath); err == nil && !info.IsDir() {
				apps = append(apps, item.Name())
			}
		}
	}
	sort.Strings(apps)
	return apps
}

// ResolveApp returns the app id when name is a known app.
func ResolveApp(repo repo.Repo, name string) *string {
	for _, app := range ListApps(repo, "") {
		if app == name {
			resolved := app
			return &resolved
		}
	}
	return nil
}

// DescriptorExport is the CI projection of an AppImage descriptor.
type DescriptorExport struct {
	ID            string
	Name          string
	Cask          string
	AssetPrefix   string
	TagPrefix     string
	SourceRepo    string
	SourceOwner   string
	SourceDir     string
	BuildCommand  string
	DebloatArgs   string
	BuildPackages string
	Architectures string
}

// DescriptorExportOf builds the CI projection.
func DescriptorExportOf(descriptor *AppImageDescriptor) DescriptorExport {
	architectures, _ := jscompat.MarshalCompact(descriptor.Architectures)
	return DescriptorExport{
		ID:            descriptor.ID,
		Name:          descriptor.AppName,
		Cask:          descriptor.Cask,
		AssetPrefix:   descriptor.AssetPrefix,
		TagPrefix:     descriptor.TagPrefix,
		SourceRepo:    descriptor.SourceRepo,
		SourceOwner:   descriptor.SourceOwner,
		SourceDir:     descriptor.SourceDir,
		BuildCommand:  descriptor.BuildCommand,
		DebloatArgs:   descriptor.DebloatArgs,
		BuildPackages: strings.Join(descriptor.BuildPackages, " "),
		Architectures: string(architectures),
	}
}

// DescriptorLines renders the env or output projection lines.
func DescriptorLines(descriptor *AppImageDescriptor, format string) []string {
	values := DescriptorExportOf(descriptor)
	if format == "output" {
		return []string{
			"id=" + values.ID,
			"name=" + values.Name,
			"cask=" + values.Cask,
			"asset_prefix=" + values.AssetPrefix,
			"tag_prefix=" + values.TagPrefix,
			"source_repo=" + values.SourceRepo,
			"source_owner=" + values.SourceOwner,
			"source_dir=" + values.SourceDir,
			"build_command=" + values.BuildCommand,
			"debloat_args=" + values.DebloatArgs,
			"build_packages=" + values.BuildPackages,
			"architectures=" + values.Architectures,
		}
	}
	return []string{
		"APP_ID=" + values.ID,
		"APP_NAME=" + values.Name,
		"APP_CASK=" + values.Cask,
		"ASSET_PREFIX=" + values.AssetPrefix,
		"TAG_PREFIX=" + values.TagPrefix,
		"SOURCE_REPO=" + values.SourceRepo,
		"SOURCE_OWNER=" + values.SourceOwner,
		"SOURCE_DIR=" + values.SourceDir,
		"BUILD_COMMAND=" + values.BuildCommand,
		"DEBLOAT_ARGS=" + values.DebloatArgs,
		"BUILD_PACKAGES=" + values.BuildPackages,
		"APP_ARCHITECTURES=" + values.Architectures,
	}
}

// MarshalPretty renders any value as two-space pretty JSON plus newline.
func MarshalPretty(value any) ([]byte, error) {
	compact, err := jscompat.MarshalCompact(value)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}
