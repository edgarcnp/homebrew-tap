package descriptor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/core"
)

func decodeJSONFile(path string) (any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing data")
	}
	return value, nil
}

func requireFile(root, relative, label string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rootAbs = filepath.Clean(rootAbs)
	full := filepath.Clean(filepath.Join(rootAbs, relative))
	if full != rootAbs && !strings.HasPrefix(full, rootAbs+string(filepath.Separator)) {
		return failf("%s must stay inside %s: %s", label, rootAbs, relative)
	}
	info, err := os.Stat(full)
	if err != nil {
		return failf("%s does not exist: %s", label, relative)
	}
	if !info.Mode().IsRegular() {
		return failf("%s is not a file: %s", label, relative)
	}
	return nil
}

func verifyReferencedFiles(descriptor *Descriptor, repo core.Repo) error {
	if descriptor.Kind == KindFont || descriptor.AppImage == nil {
		return nil
	}
	app := descriptor.AppImage
	appDir := repo.AppDir(app.ID)
	label := "apps/" + app.ID + "/app.json"
	if err := requireFile(appDir, app.DesktopTemplate, label+".desktopTemplate"); err != nil {
		return err
	}
	if app.Icon.Base == "app" {
		if err := requireFile(appDir, app.Icon.Source, label+".icon.source"); err != nil {
			return err
		}
	}
	if app.Updater.Hook != "" {
		if err := requireFile(appDir, app.Updater.Hook, label+".updater.hook"); err != nil {
			return err
		}
	}
	for index, file := range app.ExtraFiles {
		if err := requireFile(appDir, file.Source, fmt.Sprintf("%s.extraFiles[%d].source", label, index)); err != nil {
			return err
		}
	}
	if app.Artifact.Kind == "mozilla-release" {
		if err := requireFile(repo.Root, app.Artifact.MozillaRelease.KeyPath, label+".artifact.keyPath"); err != nil {
			return err
		}
	}
	return nil
}

func locate(repo core.Repo, app string) (string, string, bool) {
	for _, root := range []string{"apps", "fonts"} {
		path := repo.DescriptorPath(app, root)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return root, path, true
		}
	}
	return "", "", false
}

// LoadDescriptor loads and validates one app descriptor from the repo.
func LoadDescriptor(repo core.Repo, app string) (*Descriptor, error) {
	if !core.AppID.MatchString(app) {
		return nil, failf("Invalid app name: %s", app)
	}
	root, file, found := locate(repo, app)
	if !found {
		return nil, failf("Unknown app \"%s\" (no packaging/apps or packaging/fonts entry)", app)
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
func LoadAppImageDescriptor(repo core.Repo, app string) (*AppImageDescriptor, error) {
	descriptor, err := LoadDescriptor(repo, app)
	if err != nil {
		return nil, err
	}
	if descriptor.Kind != KindAppImage {
		return nil, failf("%s is a %s app: it has no AppImage build", app, descriptor.Kind)
	}
	return descriptor.AppImage, nil
}

// ListApps lists app ids, optionally filtered by kind.
func ListApps(repo core.Repo, kind string) []string {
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
			if !item.IsDir() {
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
func ResolveApp(repo core.Repo, name string) *string {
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
	architectures, _ := core.MarshalJSONCompact(descriptor.Architectures)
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
	compact, err := core.MarshalJSONCompact(value)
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
