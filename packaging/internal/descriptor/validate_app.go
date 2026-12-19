package descriptor

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

func validateIdentity(descriptor Descriptor, expectedID, label string) error {
	id := descriptor.DescriptorID()
	if id != expectedID {
		return failf("%s: id %s does not match directory %s", label, id, expectedID)
	}
	switch value := descriptor.(type) {
	case *FontDescriptor:
		if value == nil {
			return failf("font descriptor is missing")
		}
		font := value
		if font.ID != font.Cask {
			return failf("%s.id (%s) must equal cask (%s)", label, font.ID, font.Cask)
		}
		return nil
	case *AppImageDescriptor:
		if value == nil {
			return failf("appimage descriptor is missing")
		}
		app := value
		if app.ID != app.Cask {
			return failf("%s.id (%s) must equal cask (%s)", label, app.ID, app.Cask)
		}
		if app.AssetPrefix != app.Cask {
			return failf("%s.assetPrefix (%s) must equal cask (%s)", label, app.AssetPrefix, app.Cask)
		}
		if err := relativePathCheck(app.SourceDir, label+".sourceDir"); err != nil {
			return err
		}
		expectedSourceDir := "packaging/apps/" + expectedID
		if app.SourceDir != expectedSourceDir {
			return failf("%s.sourceDir must be %s: %s", label, expectedSourceDir, app.SourceDir)
		}
		for _, part := range strings.Split(app.SourceRepo, "/") {
			if part == "." || part == ".." {
				return failf("%s.sourceRepo must not contain a dot segment: %s", label, app.SourceRepo)
			}
		}
		return nil
	default:
		return failf("descriptor is missing")
	}
}

func validateText(app *AppImageDescriptor, label string) error {
	for _, field := range []struct{ value, name string }{
		{app.AppName, "appName"},
		{app.DisplayName, "displayName"},
		{app.Comment, "comment"},
		{app.BuildCommand, "buildCommand"},
		{app.DebloatArgs, "debloatArgs"},
	} {
		if err := assertSingleLine(field.value, label+"."+field.name); err != nil {
			return err
		}
	}
	if app.BuildCommand != "./build.sh" {
		return failf("%s.buildCommand must be ./build.sh", label)
	}
	if err := unique(app.BinaryTargets, label+".binaryTargets"); err != nil {
		return err
	}
	if app.Architectures != nil {
		if err := unique(app.Architectures, label+".architectures"); err != nil {
			return err
		}
	}
	for index, pkg := range app.BuildPackages {
		if err := assertMatches(pkg, archPackagePattern, fmt.Sprintf("%s.buildPackages[%d]", label, index)); err != nil {
			return err
		}
	}
	if app.HostHelpers != nil {
		if err := unique(app.HostHelpers, label+".hostHelpers"); err != nil {
			return err
		}
		for index, helper := range app.HostHelpers {
			helperLabel := fmt.Sprintf("%s.hostHelpers[%d]", label, index)
			if err := relativePathCheck(helper, helperLabel); err != nil {
				return err
			}
			if !strings.HasPrefix(helper, "bin/") || helper == "bin/" {
				return failf("%s must be a file under bin/: %s", helperLabel, helper)
			}
		}
	}
	return nil
}

func validExecLine(value string) bool {
	const prefix = "Exec="
	if !strings.HasPrefix(value, prefix) || len(value) == len(prefix) {
		return false
	}
	for _, r := range value[len(prefix):] {
		if r == '"' || r == '\\' || r == '\r' || r == '\n' {
			return false
		}
	}
	return true
}

func validatePresentation(app *AppImageDescriptor, label string) error {
	if err := relativePathCheck(app.Icon.Source, label+".icon.source"); err != nil {
		return err
	}
	if err := relativePathCheck(app.DesktopTemplate, label+".desktopTemplate"); err != nil {
		return err
	}
	if app.CaskDesktopEntry != nil {
		entry := app.CaskDesktopEntry
		if err := relativePathCheck(entry.From, label+".caskDesktopEntry.from"); err != nil {
			return err
		}
		if err := assertSingleLine(entry.Exec, label+".caskDesktopEntry.exec"); err != nil {
			return err
		}
		if !validExecLine(entry.Exec) {
			return failf("%s.caskDesktopEntry.exec must be one \"Exec=<command>\" line", label)
		}
	}
	targets := map[string]bool{}
	for index, file := range app.ExtraFiles {
		fileLabel := fmt.Sprintf("%s.extraFiles[%d]", label, index)
		if err := relativePathCheck(file.Source, fileLabel+".source"); err != nil {
			return err
		}
		if err := relativePathCheck(file.Target, fileLabel+".target"); err != nil {
			return err
		}
		if targets[file.Target] {
			return failf("%s.target duplicates %s", fileLabel, file.Target)
		}
		targets[file.Target] = true
	}
	links := map[string]bool{}
	for index, link := range app.AppDirLinks {
		linkLabel := fmt.Sprintf("%s.appDirLinks[%d]", label, index)
		if err := relativePathCheck(link.Link, linkLabel+".link"); err != nil {
			return err
		}
		if err := relativePathCheck(link.Target, linkLabel+".target"); err != nil {
			return err
		}
		if link.Link == "bin/" || link.Link == "bin" {
			return failf("%s.link must not be the staged bin directory", linkLabel)
		}
		if links[link.Link] {
			return failf("%s.link duplicates %s", linkLabel, link.Link)
		}
		links[link.Link] = true
	}
	return nil
}

func effectiveArchitectures(app *AppImageDescriptor) []string {
	if app.Architectures != nil {
		return app.Architectures
	}
	return []string{"amd64", "arm64"}
}

func isDebPayload(payload Payload) bool {
	switch p := payload.(type) {
	case *DebTreePayload:
		return p != nil
	case *DebFilesPayload:
		return p != nil
	}
	return false
}

func validateCompatibility(app *AppImageDescriptor, label string) error {
	architectures := effectiveArchitectures(app)
	payload := app.Payload
	if fontPayload, ok := payload.(*FontFilesPayload); ok && fontPayload != nil {
		return failf("%s.payload must not be font-files for an appimage descriptor", label)
	}
	switch artifact := app.Artifact.(type) {
	case *MozillaReleaseArtifact:
		if artifact == nil {
			return failf("%s.artifact is missing", label)
		}
		if tarball, ok := payload.(*TarballTreePayload); !ok || tarball == nil {
			return failf("%s.payload must be tarball-tree for a mozilla-release artifact", label)
		}
		urlTemplate := artifact.URLTemplate
		if len(architectures) > 1 && !strings.Contains(urlTemplate, "{arch}") && !strings.Contains(urlTemplate, "{appimage_arch}") {
			return failf("%s.artifact.urlTemplate must name the architecture for a multi-arch app", label)
		}
	case *UpdateManifestArtifact:
		if artifact == nil {
			return failf("%s.artifact is missing", label)
		}
		if !isDebPayload(payload) {
			return failf("%s.payload must be deb-tree or deb-files for a update-manifest artifact", label)
		}
	case *AvakotArtifact:
		if artifact == nil {
			return failf("%s.artifact is missing", label)
		}
		if !isDebPayload(payload) {
			return failf("%s.payload must be deb-tree or deb-files for a avakot artifact", label)
		}
	case *GitHubReleaseArtifact:
		if artifact == nil {
			return failf("%s.artifact is missing", label)
		}
		name := artifact.AssetNameTemplate
		if strings.HasSuffix(name, ".deb") {
			if !isDebPayload(payload) {
				return failf("%s.payload must be deb-tree or deb-files for a .deb asset", label)
			}
		} else if strings.HasSuffix(name, ".AppImage") {
			if tree, ok := payload.(*AppImageTreePayload); !ok || tree == nil {
				return failf("%s.payload must be appimage-tree for an .AppImage asset", label)
			}
		} else if strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tar.xz") || strings.HasSuffix(name, ".tar.zst") {
			if tarball, ok := payload.(*TarballTreePayload); !ok || tarball == nil {
				return failf("%s.payload must be tarball-tree for a tarball asset", label)
			}
		} else {
			return failf("%s.artifact.assetNameTemplate has an unsupported container: %s", label, name)
		}
		if len(architectures) > 1 && !strings.Contains(name, "{arch}") && !strings.Contains(name, "{appimage_arch}") {
			return failf("%s.artifact.assetNameTemplate must name the architecture for a multi-arch app", label)
		}
	}
	return nil
}

func validateFont(font *FontDescriptor, label string) error {
	if _, err := guard.AssertHTTPSURL(font.Homepage, label+".homepage"); err != nil {
		return err
	}
	if err := validateArtifact(&font.Artifact, label+".artifact", false); err != nil {
		return err
	}
	asset := font.Artifact.AssetNameTemplate
	if !strings.HasSuffix(asset, ".zip") {
		return failf("%s.artifact.assetNameTemplate must be a .zip archive: %s", label, asset)
	}
	if strings.Contains(asset, "{arch}") || strings.Contains(asset, "{appimage_arch}") {
		return failf("%s.artifact.assetNameTemplate must not name an architecture: %s", label, asset)
	}
	if err := unique(font.Payload.Files, label+".payload.files"); err != nil {
		return err
	}
	for index, file := range font.Payload.Files {
		if !fontFilePattern.MatchString(file) {
			return failf("%s.payload.files[%d] is not a font file: %s", label, index, file)
		}
	}
	return nil
}

func normalize(descriptor Descriptor) {
	app, ok := descriptor.(*AppImageDescriptor)
	if !ok || app == nil {
		return
	}
	if app.Architectures == nil {
		app.Architectures = []string{"amd64", "arm64"}
	}
	if app.BuildPackages == nil {
		app.BuildPackages = []string{}
	}
	if payload, ok := app.Payload.(*AppImageTreePayload); ok && payload != nil {
		if payload.Rename == nil {
			payload.Rename = map[string]string{}
		}
		if payload.Exclude == nil {
			payload.Exclude = []string{}
		}
	}
}

// ValidateDescriptor validates raw JSON against the descriptor schema and semantics.
func ValidateDescriptor(raw any, expectedID, root string) (Descriptor, error) {
	if root == "" {
		root = "apps"
	}
	label := root + "/" + expectedID + "/app.json"
	var object map[string]any
	switch typed := raw.(type) {
	case map[string]any:
		object = typed
	case *orderedjson.OrderedMap:
		object = make(map[string]any, len(typed.Keys())+1)
		for _, key := range typed.Keys() {
			value, _ := typed.Get(key)
			object[key] = value
		}
	default:
		return nil, failf("%s must be an object", label)
	}
	shaped := make(map[string]any, len(object)+1)
	for key, value := range object {
		shaped[key] = value
	}
	if _, present := shaped["kind"]; !present {
		shaped["kind"] = "appimage"
	}
	artifactAllowed := artifactKinds
	payloadAllowed := payloadKinds
	if shaped["kind"] == "font" {
		artifactAllowed = fontArtifacts
		payloadAllowed = fontPayloads
	}
	if err := requireKind(shaped["artifact"], label, "artifact", artifactAllowed); err != nil {
		return nil, err
	}
	if err := requireKind(shaped["payload"], label, "payload", payloadAllowed); err != nil {
		return nil, err
	}
	normalized, issue := validateSchema(appDescriptorSchema(), shaped, nil)
	if issue != nil {
		return nil, failf("%s", formatIssue(label, issue))
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return nil, failf("%s", err.Error())
	}
	var kindProbe struct {
		Kind string
	}
	if err := json.Unmarshal(data, &kindProbe); err != nil {
		return nil, failf("%s", err.Error())
	}
	var loaded Descriptor
	if kindProbe.Kind == "font" {
		var font FontDescriptor
		if err := json.Unmarshal(data, &font); err != nil {
			return nil, failf("%s", err.Error())
		}
		loaded = &font
	} else {
		var app AppImageDescriptor
		if err := json.Unmarshal(data, &app); err != nil {
			return nil, failf("%s", err.Error())
		}
		loaded = &app
	}
	locatedKind := KindAppImage
	if root == "fonts" {
		locatedKind = KindFont
	}
	if loaded.DescriptorKind() != locatedKind {
		directory := "apps"
		if loaded.DescriptorKind() == KindFont {
			directory = "fonts"
		}
		return nil, failf("%s declares kind \"%s\", which belongs under packaging/%s", label, loaded.DescriptorKind(), directory)
	}
	if err := validateIdentity(loaded, expectedID, label); err != nil {
		return nil, asDescriptorError(err)
	}
	switch value := loaded.(type) {
	case *FontDescriptor:
		if err := validateFont(value, label); err != nil {
			return nil, asDescriptorError(err)
		}
		normalize(loaded)
		return loaded, nil
	case *AppImageDescriptor:
		app := value
		if err := validateText(app, label); err != nil {
			return nil, asDescriptorError(err)
		}
		if err := validateArtifact(app.Artifact, label+".artifact", true); err != nil {
			return nil, asDescriptorError(err)
		}
		if err := validatePayload(app.Payload, label+".payload"); err != nil {
			return nil, asDescriptorError(err)
		}
		if err := validatePresentation(app, label); err != nil {
			return nil, asDescriptorError(err)
		}
		if app.Watch != nil {
			if err := validateWatch(app.Watch, label+".watch"); err != nil {
				return nil, asDescriptorError(err)
			}
		}
		if app.Smoke != nil {
			if err := validateSmoke(app.Smoke, label+".smoke"); err != nil {
				return nil, asDescriptorError(err)
			}
		}
		if app.WaylandBackend != "" && !app.WaylandOnly {
			return nil, failf("%s.waylandBackend is set on an app that opts out of the rule", label)
		}
		if err := validateUpdater(&app.Updater, label+".updater"); err != nil {
			return nil, asDescriptorError(err)
		}
		if err := validateQuickSharun(&app.QuickSharun, label+".quickSharun"); err != nil {
			return nil, asDescriptorError(err)
		}
		if err := validateCompatibility(app, label); err != nil {
			return nil, asDescriptorError(err)
		}
		normalize(loaded)
		return loaded, nil
	default:
		return nil, failf("descriptor is missing")
	}
}
