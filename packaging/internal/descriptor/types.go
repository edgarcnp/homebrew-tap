package descriptor

import (
	"encoding/json"
	"fmt"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/orderedjson"
)

// Kind is the descriptor kind.
type Kind string

const (
	KindAppImage Kind = "appimage"
	KindFont     Kind = "font"
)

// Descriptor is the validated descriptor union.
type Descriptor struct {
	Kind     Kind
	AppImage *AppImageDescriptor
	Font     *FontDescriptor
}

// MarshalJSON renders the active branch.
func (d Descriptor) MarshalJSON() ([]byte, error) {
	if d.Kind == KindFont {
		if d.Font == nil {
			return []byte("null"), nil
		}
		return orderedjson.MarshalJSONCompact(d.Font)
	}
	if d.AppImage == nil {
		return []byte("null"), nil
	}
	return orderedjson.MarshalJSONCompact(d.AppImage)
}

// ID returns the descriptor id.
func (d Descriptor) ID() string {
	if d.Kind == KindFont && d.Font != nil {
		return d.Font.ID
	}
	if d.AppImage != nil {
		return d.AppImage.ID
	}
	return ""
}

// Artifact returns the descriptor's active artifact union branch.
func (d *Descriptor) Artifact() (Artifact, error) {
	if d.Kind == KindFont {
		if d.Font == nil {
			return Artifact{}, &DescriptorError{Message: "font descriptor is missing"}
		}
		artifact := d.Font.Artifact
		return Artifact{Kind: "github-release", GitHubRelease: &artifact}, nil
	}
	if d.AppImage == nil {
		return Artifact{}, &DescriptorError{Message: "appimage descriptor is missing"}
	}
	return d.AppImage.Artifact, nil
}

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

// Artifact is the artifact union.
type Artifact struct {
	Kind           string
	GitHubRelease  *GitHubReleaseArtifact
	JSONAsset      *JSONAssetArtifact
	MozillaRelease *MozillaReleaseArtifact
	UpdateManifest *UpdateManifestArtifact
	Avakot         *AvakotArtifact
}

// MarshalJSON renders the active artifact branch.
func (a Artifact) MarshalJSON() ([]byte, error) {
	switch a.Kind {
	case "github-release":
		return orderedjson.MarshalJSONCompact(a.GitHubRelease)
	case "json-asset":
		return orderedjson.MarshalJSONCompact(a.JSONAsset)
	case "mozilla-release":
		return orderedjson.MarshalJSONCompact(a.MozillaRelease)
	case "update-manifest":
		return orderedjson.MarshalJSONCompact(a.UpdateManifest)
	case "avakot":
		return orderedjson.MarshalJSONCompact(a.Avakot)
	default:
		return nil, fmt.Errorf("unknown artifact kind: %s", a.Kind)
	}
}

// UnmarshalJSON decodes the active artifact branch.
func (a *Artifact) UnmarshalJSON(data []byte) error {
	var probe struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	a.Kind = probe.Kind
	switch probe.Kind {
	case "github-release":
		var value GitHubReleaseArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		a.GitHubRelease = &value
	case "json-asset":
		var value JSONAssetArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		a.JSONAsset = &value
	case "mozilla-release":
		var value MozillaReleaseArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		a.MozillaRelease = &value
	case "update-manifest":
		var value UpdateManifestArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		a.UpdateManifest = &value
	case "avakot":
		var value AvakotArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		a.Avakot = &value
	}
	return nil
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

// Payload is the payload union.
type Payload struct {
	Kind         string
	DebTree      *DebTreePayload
	DebFiles     *DebFilesPayload
	AppImageTree *AppImageTreePayload
	TarballTree  *TarballTreePayload
	FontFiles    *FontFilesPayload
}

// MarshalJSON renders the active payload branch.
func (p Payload) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case "deb-tree":
		return orderedjson.MarshalJSONCompact(p.DebTree)
	case "deb-files":
		return orderedjson.MarshalJSONCompact(p.DebFiles)
	case "appimage-tree":
		return orderedjson.MarshalJSONCompact(p.AppImageTree)
	case "tarball-tree":
		return orderedjson.MarshalJSONCompact(p.TarballTree)
	case "font-files":
		return orderedjson.MarshalJSONCompact(p.FontFiles)
	default:
		return nil, fmt.Errorf("unknown payload kind: %s", p.Kind)
	}
}

// UnmarshalJSON decodes the active payload branch.
func (p *Payload) UnmarshalJSON(data []byte) error {
	var probe struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	p.Kind = probe.Kind
	switch probe.Kind {
	case "deb-tree":
		var value DebTreePayload
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		p.DebTree = &value
	case "deb-files":
		var value DebFilesPayload
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		p.DebFiles = &value
	case "appimage-tree":
		var value AppImageTreePayload
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		p.AppImageTree = &value
	case "tarball-tree":
		var value TarballTreePayload
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		p.TarballTree = &value
	case "font-files":
		var value FontFilesPayload
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		p.FontFiles = &value
	}
	return nil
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
