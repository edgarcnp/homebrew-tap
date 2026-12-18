package descriptor

import (
	"encoding/json"
	"fmt"
)

// Kind is the descriptor kind.
type Kind string

const (
	KindAppImage Kind = "appimage"
	KindFont     Kind = "font"
)

// Descriptor is the validated descriptor union: *AppImageDescriptor or
// *FontDescriptor.
type Descriptor interface {
	DescriptorKind() Kind
	DescriptorID() string
	DescriptorCask() string
	DescriptorArtifact() (Artifact, error)
	descriptor()
}

func (*AppImageDescriptor) descriptor() {}

func (d *AppImageDescriptor) DescriptorKind() Kind { return KindAppImage }

func (d *AppImageDescriptor) DescriptorID() string {
	if d == nil {
		return ""
	}
	return d.ID
}

func (d *AppImageDescriptor) DescriptorCask() string {
	if d == nil {
		return ""
	}
	return d.Cask
}

func (d *AppImageDescriptor) DescriptorArtifact() (Artifact, error) {
	if d == nil {
		return nil, &DescriptorError{Message: "appimage descriptor is missing"}
	}
	return d.Artifact, nil
}

func (*FontDescriptor) descriptor() {}

func (d *FontDescriptor) DescriptorKind() Kind { return KindFont }

func (d *FontDescriptor) DescriptorID() string {
	if d == nil {
		return ""
	}
	return d.ID
}

func (d *FontDescriptor) DescriptorCask() string {
	if d == nil {
		return ""
	}
	return d.Cask
}

func (d *FontDescriptor) DescriptorArtifact() (Artifact, error) {
	if d == nil {
		return nil, &DescriptorError{Message: "font descriptor is missing"}
	}
	artifact := d.Artifact
	return &artifact, nil
}

// Artifact is the artifact union: *GitHubReleaseArtifact,
// *JSONAssetArtifact, *MozillaReleaseArtifact, *UpdateManifestArtifact or
// *AvakotArtifact.
type Artifact interface {
	artifact()
}

func (*GitHubReleaseArtifact) artifact()  {}
func (*JSONAssetArtifact) artifact()      {}
func (*MozillaReleaseArtifact) artifact() {}
func (*UpdateManifestArtifact) artifact() {}
func (*AvakotArtifact) artifact()         {}

// ArtifactKind names the concrete artifact branch, or empty for nil.
func ArtifactKind(a Artifact) string {
	switch a.(type) {
	case *GitHubReleaseArtifact:
		return "github-release"
	case *JSONAssetArtifact:
		return "json-asset"
	case *MozillaReleaseArtifact:
		return "mozilla-release"
	case *UpdateManifestArtifact:
		return "update-manifest"
	case *AvakotArtifact:
		return "avakot"
	default:
		return ""
	}
}

func unmarshalArtifact(data []byte) (Artifact, error) {
	var probe struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, err
	}
	switch probe.Kind {
	case "github-release":
		var value GitHubReleaseArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "json-asset":
		var value JSONAssetArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "mozilla-release":
		var value MozillaReleaseArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "update-manifest":
		var value UpdateManifestArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "avakot":
		var value AvakotArtifact
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	default:
		return nil, fmt.Errorf("Unknown artifact kind: %s", probe.Kind)
	}
}

// Payload is the payload union: *DebTreePayload, *DebFilesPayload,
// *AppImageTreePayload, *TarballTreePayload or *FontFilesPayload.
type Payload interface {
	payload()
}

func (*DebTreePayload) payload()      {}
func (*DebFilesPayload) payload()     {}
func (*AppImageTreePayload) payload() {}
func (*TarballTreePayload) payload()  {}
func (*FontFilesPayload) payload()    {}

// PayloadKind names the concrete payload branch, or empty for nil.
func PayloadKind(p Payload) string {
	switch p.(type) {
	case *DebTreePayload:
		return "deb-tree"
	case *DebFilesPayload:
		return "deb-files"
	case *AppImageTreePayload:
		return "appimage-tree"
	case *TarballTreePayload:
		return "tarball-tree"
	case *FontFilesPayload:
		return "font-files"
	default:
		return ""
	}
}

func unmarshalPayload(data []byte) (Payload, error) {
	var probe struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, err
	}
	switch probe.Kind {
	case "deb-tree":
		var value DebTreePayload
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "deb-files":
		var value DebFilesPayload
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "appimage-tree":
		var value AppImageTreePayload
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "tarball-tree":
		var value TarballTreePayload
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	case "font-files":
		var value FontFilesPayload
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return &value, nil
	default:
		return nil, fmt.Errorf("Unknown payload kind: %s", probe.Kind)
	}
}

// UnmarshalJSON decodes the descriptor and its artifact/payload branches.
func (d *AppImageDescriptor) UnmarshalJSON(data []byte) error {
	type plain AppImageDescriptor
	aux := struct {
		Artifact json.RawMessage `json:"artifact"`
		Payload  json.RawMessage `json:"payload"`
		*plain
	}{plain: (*plain)(d)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if len(aux.Artifact) > 0 {
		artifact, err := unmarshalArtifact(aux.Artifact)
		if err != nil {
			return err
		}
		d.Artifact = artifact
	}
	if len(aux.Payload) > 0 {
		payload, err := unmarshalPayload(aux.Payload)
		if err != nil {
			return err
		}
		d.Payload = payload
	}
	return nil
}
