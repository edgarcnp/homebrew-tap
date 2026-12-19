package descriptor

import (
	"encoding/json"
	"fmt"
)

// WatchConfig is the release-watch block.
type WatchConfig struct {
	FeedURL        string `json:"feedUrl"`
	VersionPattern string `json:"versionPattern"`
	SkipPattern    string `json:"skipPattern,omitempty"`
	Repo           string `json:"repo,omitempty"`
	Format         string `json:"format"`
	VersionField   string `json:"versionField,omitempty"`
}

// IconConfig is the icon stanza.
type IconConfig struct {
	Source string `json:"source"`
	Size   string `json:"size"`
	Base   string `json:"base,omitempty"`
}

// CaskDesktopEntry is the payload desktop entry the cask rewrites.
type CaskDesktopEntry struct {
	From string `json:"from"`
	Exec string `json:"exec"`
}

// ExtraFile is a verbatim file copied from the app dir.
type ExtraFile struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// AppDirLink is a relative symlink created in the AppDir.
type AppDirLink struct {
	Link   string `json:"link"`
	Target string `json:"target"`
}

// SmokeConfig holds smoke-gate exceptions.
type SmokeConfig struct {
	IgnoreDefunct []string `json:"ignoreDefunct,omitempty"`
}

// GitHubReleaseArtifact resolves an asset from a GitHub release.
type GitHubReleaseArtifact struct {
	Kind              string `json:"kind"`
	Repository        string `json:"repository"`
	AssetNameTemplate string `json:"assetNameTemplate"`
	TagPrefix         string `json:"tagPrefix"`
	PackageName       string `json:"packageName"`
}

// JSONAssetArtifact resolves an asset from a pinned JSON feed.
type JSONAssetArtifact struct {
	Kind          string   `json:"kind"`
	URL           string   `json:"url"`
	DownloadHosts []string `json:"downloadHosts"`
	URLField      string   `json:"urlField"`
	SHA256Field   string   `json:"sha256Field"`
	VersionField  string   `json:"versionField"`
	PackageName   string   `json:"packageName"`
}

// MozillaReleaseArtifact resolves a signed Mozilla release tarball.
type MozillaReleaseArtifact struct {
	Kind              string `json:"kind"`
	URLTemplate       string `json:"urlTemplate"`
	SignatureTemplate string `json:"signatureTemplate"`
	PackageName       string `json:"packageName"`
	Fingerprint       string `json:"fingerprint"`
	KeyPath           string `json:"keyPath"`
}

// UpdateManifestArtifact resolves an asset from a JSON update manifest.
type UpdateManifestArtifact struct {
	Kind          string   `json:"kind"`
	Repository    string   `json:"repository"`
	PackageName   string   `json:"packageName"`
	AssetTemplate string   `json:"assetTemplate"`
	DownloadHosts []string `json:"downloadHosts"`
}

// AvakotArtifact resolves an asset from an avakot manifest.
type AvakotArtifact struct {
	Kind          string   `json:"kind"`
	Repository    string   `json:"repository"`
	PackageName   string   `json:"packageName"`
	AssetTemplate string   `json:"assetTemplate"`
	DownloadHosts []string `json:"downloadHosts"`
}

// DebTreePayload stages one directory into bin/.
type DebTreePayload struct {
	Kind string `json:"kind"`
	Tree string `json:"tree"`
}

// DebFilesTree is one extra directory staged at an AppDir path.
type DebFilesTree struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// DebFilesPayload stages selected deb files into bin/.
type DebFilesPayload struct {
	Kind  string         `json:"kind"`
	Files []string       `json:"files"`
	Trees []DebFilesTree `json:"trees,omitempty"`
}

// AppImageTreePayload stages an extracted AppImage tree.
type AppImageTreePayload struct {
	Kind          string            `json:"kind"`
	Rename        map[string]string `json:"rename"`
	Exclude       []string          `json:"exclude"`
	MoveUsrToRoot bool              `json:"moveUsrToRoot"`
}

// TarballTreePayload stages an extracted tarball tree.
type TarballTreePayload struct {
	Kind    string    `json:"kind"`
	Root    string    `json:"root,omitempty"`
	Target  string    `json:"target,omitempty"`
	Exclude *[]string `json:"exclude,omitempty"`
}

// FontFilesPayload lists archive entries a font cask installs.
type FontFilesPayload struct {
	Kind  string   `json:"kind"`
	Files []string `json:"files"`
}

// JSONKeyRemoval removes keys from a JSON config file.
type JSONKeyRemoval struct {
	File string   `json:"file"`
	Keys []string `json:"keys"`
}

// PatchTargets is either "all" or a non-empty list of relative paths.
type PatchTargets struct {
	All   bool
	Paths []string
}

// MarshalJSON renders "all" or the path array.
func (t PatchTargets) MarshalJSON() ([]byte, error) {
	if t.All {
		return []byte("\"all\""), nil
	}
	paths := t.Paths
	if paths == nil {
		paths = []string{}
	}
	return json.Marshal(paths)
}

// UnmarshalJSON decodes "all" or the path array.
func (t *PatchTargets) UnmarshalJSON(data []byte) error {
	var word string
	if err := json.Unmarshal(data, &word); err == nil {
		if word == "all" {
			t.All = true
			return nil
		}
		return fmt.Errorf("invalid patch targets: %s", word)
	}
	var paths []string
	if err := json.Unmarshal(data, &paths); err != nil {
		return err
	}
	t.Paths = paths
	return nil
}

// EndpointPatch patches an updater endpoint string.
type EndpointPatch struct {
	From              string       `json:"from"`
	TextReplacement   string       `json:"textReplacement"`
	BinaryReplacement string       `json:"binaryReplacement"`
	Targets           PatchTargets `json:"targets"`
}

// FeedRemoval removes update feed files.
type FeedRemoval struct {
	Paths    []string `json:"paths"`
	Required bool     `json:"required"`
}

// ResidualScan scans for surviving updater endpoints.
type ResidualScan struct {
	Patterns []string `json:"patterns"`
	Severity string   `json:"severity"`
}

// UpdaterConfig is updater neutralization configuration.
type UpdaterConfig struct {
	RemoveJSONKeys *JSONKeyRemoval `json:"removeJsonKeys,omitempty"`
	PatchEndpoint  *EndpointPatch  `json:"patchEndpoint,omitempty"`
	RemoveFeed     *FeedRemoval    `json:"removeFeed,omitempty"`
	Env            *EnvMap         `json:"env,omitempty"`
	Hook           string          `json:"hook,omitempty"`
	ResidualScan   *ResidualScan   `json:"residualScan,omitempty"`
}

// QuickSharunConfig is quick-sharun configuration.
type QuickSharunConfig struct {
	Hooks     *[]string `json:"hooks,omitempty"`
	Libraries *[]string `json:"libraries,omitempty"`
	Targets   *[]string `json:"targets,omitempty"`
	Env       *EnvMap   `json:"env,omitempty"`
}

// AppImageDescriptor is a validated AppImage descriptor.
type AppImageDescriptor struct {
	Kind             string            `json:"kind"`
	ID               string            `json:"id"`
	AppName          string            `json:"appName"`
	DisplayName      string            `json:"displayName"`
	Comment          string            `json:"comment"`
	DesktopID        string            `json:"desktopId,omitempty"`
	Cask             string            `json:"cask"`
	Watch            *WatchConfig      `json:"watch,omitempty"`
	AssetPrefix      string            `json:"assetPrefix"`
	TagPrefix        string            `json:"tagPrefix"`
	SourceRepo       string            `json:"sourceRepo"`
	SourceOwner      string            `json:"sourceOwner"`
	SourceDir        string            `json:"sourceDir"`
	BuildCommand     string            `json:"buildCommand"`
	DebloatArgs      string            `json:"debloatArgs"`
	BuildPackages    []string          `json:"buildPackages"`
	Architectures    []string          `json:"architectures"`
	BinaryTargets    []string          `json:"binaryTargets"`
	HostHelpers      []string          `json:"hostHelpers,omitempty"`
	Artifact         Artifact          `json:"artifact"`
	Payload          Payload           `json:"payload"`
	Icon             IconConfig        `json:"icon"`
	DesktopTemplate  string            `json:"desktopTemplate"`
	CaskDesktopEntry *CaskDesktopEntry `json:"caskDesktopEntry,omitempty"`
	ExtraFiles       []ExtraFile       `json:"extraFiles,omitempty"`
	AppDirLinks      []AppDirLink      `json:"appDirLinks,omitempty"`
	Smoke            *SmokeConfig      `json:"smoke,omitempty"`
	WaylandOnly      bool              `json:"waylandOnly"`
	WaylandBackend   string            `json:"waylandBackend,omitempty"`
	Updater          UpdaterConfig     `json:"updater"`
	QuickSharun      QuickSharunConfig `json:"quickSharun"`

	desktopTemplateText string
}

// DesktopTemplateText returns the template content read during loading.
func (a *AppImageDescriptor) DesktopTemplateText() string {
	if a == nil {
		return ""
	}
	return a.desktopTemplateText
}

// FontDescriptor is a validated font descriptor.
type FontDescriptor struct {
	Kind     string                `json:"kind"`
	ID       string                `json:"id"`
	Cask     string                `json:"cask"`
	AppName  string                `json:"appName"`
	Homepage string                `json:"homepage"`
	Channel  string                `json:"channel"`
	Artifact GitHubReleaseArtifact `json:"artifact"`
	Payload  FontFilesPayload      `json:"payload"`
}
