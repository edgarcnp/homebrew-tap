package descriptor

import (
	"fmt"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/placeholder"
)

func validateArtifact(artifact Artifact, label string, requirePlaceholder bool) error {
	switch a := artifact.(type) {
	case *GitHubReleaseArtifact:
		if a == nil {
			return failf("%s is missing", label)
		}
		if err := assertMatches(a.Repository, guard.GitHubAPIRepository, label+".repository"); err != nil {
			return err
		}
		if requirePlaceholder && !placeholder.HasPlaceholder(a.AssetNameTemplate) {
			return failf("%s.assetNameTemplate must contain a placeholder: %s", label, a.AssetNameTemplate)
		}
		allowedPlaceholders := map[string]bool{"version": true, "arch": true, "appimage_arch": true}
		for _, token := range placeholder.Placeholders(a.AssetNameTemplate) {
			if !allowedPlaceholders[token] {
				return failf("%s.assetNameTemplate has an unknown placeholder: {%s}", label, token)
			}
		}
		if err := assertMatches(a.TagPrefix, guard.SafeReference, label+".tagPrefix"); err != nil {
			return err
		}
		if err := assertMatches(a.PackageName, guard.SafeReference, label+".packageName"); err != nil {
			return err
		}
	case *JSONAssetArtifact:
		if a == nil {
			return failf("%s is missing", label)
		}
		if _, err := guard.AssertHTTPSURL(a.URL, label+".url"); err != nil {
			return err
		}
		if err := unique(a.DownloadHosts, label+".downloadHosts"); err != nil {
			return err
		}
		for index, host := range a.DownloadHosts {
			if err := assertSafeName(host, fmt.Sprintf("%s.downloadHosts[%d]", label, index)); err != nil {
				return err
			}
		}
		if err := assertMatches(a.PackageName, guard.SafeReference, label+".packageName"); err != nil {
			return err
		}
	case *MozillaReleaseArtifact:
		if a == nil {
			return failf("%s is missing", label)
		}
		if _, err := guard.AssertHTTPSURL(a.URLTemplate, label+".urlTemplate"); err != nil {
			return err
		}
		if !strings.Contains(a.URLTemplate, "{version}") {
			return failf("%s.urlTemplate must contain {version}: %s", label, a.URLTemplate)
		}
		if !strings.Contains(a.SignatureTemplate, "{url}") {
			return failf("%s.signatureTemplate must contain {url}: %s", label, a.SignatureTemplate)
		}
		if err := relativePathCheck(a.KeyPath, label+".keyPath"); err != nil {
			return err
		}
		if err := assertMatches(a.PackageName, guard.SafeReference, label+".packageName"); err != nil {
			return err
		}
	case *UpdateManifestArtifact:
		if a == nil {
			return failf("%s is missing", label)
		}
		if _, err := guard.AssertHTTPSURL(a.Repository, label+".repository"); err != nil {
			return err
		}
		if err := unique(a.DownloadHosts, label+".downloadHosts"); err != nil {
			return err
		}
		for index, host := range a.DownloadHosts {
			if err := assertSafeName(host, fmt.Sprintf("%s.downloadHosts[%d]", label, index)); err != nil {
				return err
			}
		}
		if !strings.Contains(a.AssetTemplate, "{arch}") {
			return failf("%s.assetTemplate must contain {arch}: %s", label, a.AssetTemplate)
		}
		if err := assertMatches(a.PackageName, guard.SafeReference, label+".packageName"); err != nil {
			return err
		}
	case *AvakotArtifact:
		if a == nil {
			return failf("%s is missing", label)
		}
		if _, err := guard.AssertHTTPSURL(a.Repository, label+".repository"); err != nil {
			return err
		}
		if err := unique(a.DownloadHosts, label+".downloadHosts"); err != nil {
			return err
		}
		for index, host := range a.DownloadHosts {
			if err := assertSafeName(host, fmt.Sprintf("%s.downloadHosts[%d]", label, index)); err != nil {
				return err
			}
		}
		if err := assertMatches(a.PackageName, guard.SafeReference, label+".packageName"); err != nil {
			return err
		}
	default:
		return failf("Unknown artifact kind: %s", ArtifactKind(artifact))
	}
	return nil
}

var reservedAppDirTargets = map[string]bool{
	".env":       true,
	"AppRun":     true,
	"AppRun.lib": true,
	"AppRun.sh":  true,
	"dash":       true,
	"sharun":     true,
}

func assertStageableTreeTarget(target, label string) error {
	root := strings.Split(target, "/")[0]
	if root == "bin" {
		return failf("%s must stay outside bin/, which deb-files stages: %s", label, target)
	}
	if root == "shared" || reservedAppDirTargets[root] {
		return failf("%s is reserved by the pack stages: %s", label, target)
	}
	return nil
}

func validatePayload(payload Payload, label string) error {
	switch p := payload.(type) {
	case *DebTreePayload:
		if p == nil {
			return failf("%s is missing", label)
		}
		return relativePathCheck(p.Tree, label+".tree")
	case *DebFilesPayload:
		if p == nil {
			return failf("%s is missing", label)
		}
		for index, file := range p.Files {
			if err := relativePathCheck(file, fmt.Sprintf("%s.files[%d]", label, index)); err != nil {
				return err
			}
		}
		targets := map[string]bool{}
		for index, tree := range p.Trees {
			if err := relativePathCheck(tree.Source, fmt.Sprintf("%s.trees[%d].source", label, index)); err != nil {
				return err
			}
			targetLabel := fmt.Sprintf("%s.trees[%d].target", label, index)
			if err := relativePathCheck(tree.Target, targetLabel); err != nil {
				return err
			}
			if err := assertStageableTreeTarget(tree.Target, targetLabel); err != nil {
				return err
			}
			if targets[tree.Target] {
				return failf("%s duplicates %s", targetLabel, tree.Target)
			}
			targets[tree.Target] = true
		}
	case *AppImageTreePayload:
		if p == nil {
			return failf("%s is missing", label)
		}
		keys := make([]string, 0, len(p.Rename))
		for key := range p.Rename {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, from := range keys {
			if err := assertSafeName(from, label+".rename key"); err != nil {
				return err
			}
			if err := relativePathCheck(p.Rename[from], label+".rename."+from); err != nil {
				return err
			}
		}
		for index, entry := range p.Exclude {
			if err := topLevelEntry(entry, fmt.Sprintf("%s.exclude[%d]", label, index)); err != nil {
				return err
			}
		}
	case *TarballTreePayload:
		if p == nil {
			return failf("%s is missing", label)
		}
		if p.Root != "" {
			if err := relativePathCheck(p.Root, label+".root"); err != nil {
				return err
			}
		}
		if p.Exclude != nil {
			for index, entry := range *p.Exclude {
				if err := topLevelEntry(entry, fmt.Sprintf("%s.exclude[%d]", label, index)); err != nil {
					return err
				}
			}
		}
	case *FontFilesPayload:
		if p == nil {
			return failf("%s is missing", label)
		}
	default:
		return failf("Unknown payload kind: %s", PayloadKind(payload))
	}
	return nil
}
