package descriptor

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/placeholder"
)

var (
	artifactKinds = []string{"github-release", "json-asset", "mozilla-release", "update-manifest", "avakot"}
	payloadKinds  = []string{"deb-tree", "deb-files", "appimage-tree", "tarball-tree", "font-files"}
	fontArtifacts = []string{"github-release"}
	fontPayloads  = []string{"font-files"}

	envKeyPattern       = regexp.MustCompile("^[A-Z][A-Z0-9_]*$")
	hookNamePattern     = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*$")
	defunctNamePattern  = regexp.MustCompile("^[A-Za-z0-9._+-]{1,15}$")
	archPackagePattern  = regexp.MustCompile("^[a-z0-9][a-z0-9@._+-]*$")
	fontFilePattern     = regexp.MustCompile("(?i)\\.(?:ttf|otf|ttc|woff2?)$")
	githubReleaseFields = []string{"tag_name", "name"}
)

func failf(format string, args ...any) error {
	return &DescriptorError{Message: fmt.Sprintf(format, args...)}
}

func asDescriptorError(err error) error {
	if err == nil {
		return nil
	}
	var descriptorErr *DescriptorError
	if errors.As(err, &descriptorErr) {
		return err
	}
	return &DescriptorError{Message: err.Error()}
}

func jsValueString(value any) string {
	switch v := value.(type) {
	case undefinedValue:
		return "undefined"
	case nil:
		return "null"
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(value)
	}
}

func requireKind(value any, label, key string, allowed []string) error {
	if _, ok := objectKeys(value); !ok {
		return failf("%s.%s must be an object", label, key)
	}
	rawKind, present := objectGet(value, "kind")
	if !present {
		return failf("Unknown %s kind: undefined", key)
	}
	kind, ok := rawKind.(string)
	if !ok || !containsValue(allowed, kind) {
		return failf("Unknown %s kind: %s", key, jsValueString(rawKind))
	}
	return nil
}

func relativePathCheck(value, label string) error {
	if strings.HasPrefix(value, "/") || containsValue(strings.Split(value, "/"), "..") {
		return failf("%s must be a repository-relative path: %s", label, value)
	}
	return nil
}

func topLevelEntry(value, label string) error {
	if strings.Contains(value, "/") || strings.Contains(value, "..") {
		return failf("%s must be a top-level name or glob: %s", label, value)
	}
	return nil
}

func compiledPattern(value, label string) error {
	if _, err := regexp.Compile(translateJSRegex(value)); err != nil {
		return failf("%s must be a valid regular expression: %s", label, value)
	}
	return nil
}

func unique(values []string, label string) error {
	seen := map[string]bool{}
	for index, value := range values {
		if seen[value] {
			return failf("%s[%d] duplicates %s", label, index, value)
		}
		seen[value] = true
	}
	return nil
}

func assertSingleLine(value, label string) error {
	_, err := guard.SingleLine(value, label)
	return err
}

func assertMatches(value string, pattern *regexp.Regexp, label string) error {
	return guard.Matches(value, pattern, label)
}

func assertSafeName(value, label string) error {
	return guard.SafeName(value, label)
}

func validateArtifact(artifact *Artifact, label string, requirePlaceholder bool) error {
	switch artifact.Kind {
	case "github-release":
		a := artifact.GitHubRelease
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
	case "json-asset":
		a := artifact.JSONAsset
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
	case "mozilla-release":
		a := artifact.MozillaRelease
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
	case "update-manifest":
		a := artifact.UpdateManifest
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
	case "avakot":
		a := artifact.Avakot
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

func validatePayload(payload *Payload, label string) error {
	switch payload.Kind {
	case "deb-tree":
		return relativePathCheck(payload.DebTree.Tree, label+".tree")
	case "deb-files":
		p := payload.DebFiles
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
	case "appimage-tree":
		p := payload.AppImageTree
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
	case "tarball-tree":
		p := payload.TarballTree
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
	}
	return nil
}

func validateEnvMap(env *EnvMap, label string) error {
	if env == nil {
		return nil
	}
	for _, key := range env.Keys() {
		if !envKeyPattern.MatchString(key) {
			return failf("%s.env key is not a valid name: %s", label, key)
		}
		value, _ := env.Get(key)
		if err := assertSingleLine(value, label+".env."+key); err != nil {
			return err
		}
	}
	return nil
}

func validateUpdater(updater *UpdaterConfig, label string) error {
	if updater.RemoveJSONKeys != nil {
		r := updater.RemoveJSONKeys
		if err := relativePathCheck(r.File, label+".removeJsonKeys.file"); err != nil {
			return err
		}
		for index, key := range r.Keys {
			if err := assertSingleLine(key, fmt.Sprintf("%s.removeJsonKeys.keys[%d]", label, index)); err != nil {
				return err
			}
		}
	}
	if updater.PatchEndpoint != nil {
		p := updater.PatchEndpoint
		if err := assertSingleLine(p.From, label+".patchEndpoint.from"); err != nil {
			return err
		}
		if err := assertSingleLine(p.TextReplacement, label+".patchEndpoint.textReplacement"); err != nil {
			return err
		}
		if err := assertSingleLine(p.BinaryReplacement, label+".patchEndpoint.binaryReplacement"); err != nil {
			return err
		}
		if err := guard.SameLength(p.From, p.BinaryReplacement, label+".patchEndpoint"); err != nil {
			return err
		}
		if !p.Targets.All {
			for index, target := range p.Targets.Paths {
				if err := relativePathCheck(target, fmt.Sprintf("%s.patchEndpoint.targets[%d]", label, index)); err != nil {
					return err
				}
			}
		}
	}
	if updater.RemoveFeed != nil {
		for index, feed := range updater.RemoveFeed.Paths {
			if err := relativePathCheck(feed, fmt.Sprintf("%s.removeFeed.paths[%d]", label, index)); err != nil {
				return err
			}
		}
	}
	if err := validateEnvMap(updater.Env, label); err != nil {
		return err
	}
	if updater.Hook != "" {
		if err := relativePathCheck(updater.Hook, label+".hook"); err != nil {
			return err
		}
	}
	if updater.ResidualScan != nil {
		for index, pattern := range updater.ResidualScan.Patterns {
			if err := assertSingleLine(pattern, fmt.Sprintf("%s.residualScan.patterns[%d]", label, index)); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateQuickSharun(config *QuickSharunConfig, label string) error {
	if config.Hooks != nil {
		for index, hook := range *config.Hooks {
			if !hookNamePattern.MatchString(hook) {
				return failf("%s.hooks[%d] is not a hook name: %s", label, index, hook)
			}
		}
	}
	if config.Libraries != nil {
		for index, library := range *config.Libraries {
			libraryLabel := fmt.Sprintf("%s.libraries[%d]", label, index)
			if err := assertSingleLine(library, libraryLabel); err != nil {
				return err
			}
			if !strings.HasPrefix(library, "/") {
				return failf("%s must be an absolute path: %s", libraryLabel, library)
			}
		}
	}
	if config.Targets != nil {
		targets := map[string]bool{}
		names := map[string]bool{}
		for index, target := range *config.Targets {
			targetLabel := fmt.Sprintf("%s.targets[%d]", label, index)
			if err := relativePathCheck(target, targetLabel); err != nil {
				return err
			}
			if target == "bin" || strings.HasPrefix(target, "bin/") {
				return failf("%s is a staged bin/ file, which is a target already: %s", targetLabel, target)
			}
			if targets[target] {
				return failf("%s duplicates %s", targetLabel, target)
			}
			targets[target] = true
			index := strings.LastIndex(target, "/")
			name := target[index+1:]
			if names[name] {
				return failf("%s shares the basename %s with another target", targetLabel, name)
			}
			names[name] = true
		}
	}
	return validateEnvMap(config.Env, label)
}

func validateSmoke(smoke *SmokeConfig, label string) error {
	if len(smoke.IgnoreDefunct) == 0 {
		return failf("%s.ignoreDefunct must not be empty", label)
	}
	seen := map[string]bool{}
	for index, name := range smoke.IgnoreDefunct {
		if !defunctNamePattern.MatchString(name) {
			return failf("%s.ignoreDefunct[%d] is not a process name: %s", label, index, name)
		}
		if seen[name] {
			return failf("%s.ignoreDefunct[%d] duplicates %s", label, index, name)
		}
		seen[name] = true
	}
	return nil
}

func validateWatch(watch *WatchConfig, label string) error {
	if _, err := guard.AssertHTTPSURL(watch.FeedURL, label+".feedUrl"); err != nil {
		return err
	}
	readsGitHubRelease := watch.Format == "github-release" ||
		(watch.Format == "json" && guard.GitHubReleasesAPI.MatchString(watch.FeedURL))
	if readsGitHubRelease {
		if !guard.GitHubReleaseFeed.MatchString(watch.FeedURL) {
			return failf("%s.feedUrl must be a GitHub latest-release URL (https://api.github.com/repos/<owner>/<repo>/releases/latest): %s", label, watch.FeedURL)
		}
		if watch.Format == "json" && watch.VersionField != "" && !containsValue(githubReleaseFields, watch.VersionField) {
			return failf("%s.versionField must be tag_name or name when the watch reads a GitHub release object: %s", label, watch.VersionField)
		}
		if watch.Repo != "" {
			expected := "https://api.github.com/repos/" + watch.Repo + "/releases/latest"
			if strings.TrimRight(watch.FeedURL, "/") != expected {
				return failf("%s.feedUrl does not match watch.repo %s", label, watch.Repo)
			}
		}
	}
	if err := compiledPattern(watch.VersionPattern, label+".versionPattern"); err != nil {
		return err
	}
	if watch.SkipPattern != "" {
		if err := compiledPattern(watch.SkipPattern, label+".skipPattern"); err != nil {
			return err
		}
	}
	if watch.Format == "json" {
		if watch.VersionField == "" {
			return failf("%s.versionField is required when format is \"json\"", label)
		}
	} else if watch.VersionField != "" {
		return failf("%s.versionField requires format \"json\"", label)
	}
	return nil
}
