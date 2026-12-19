package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/atomicfile"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
)

// Metadata is the document artifact resolvers emit and the build pipeline
// reads. JSON key names are part of the contract.
type Metadata struct {
	Package        string            `json:"package"`
	Version        string            `json:"version"`
	Architecture   arch.Architecture `json:"architecture"`
	RepositoryPath string            `json:"repositoryPath"`
	SHA256         string            `json:"sha256"`
	Size           int64             `json:"size"`
	Repository     string            `json:"repository"`
	Path           *string           `json:"path"`
}

func metadataString(record map[string]any, key, label string) (string, error) {
	raw, ok := record[key]
	if !ok {
		return "", fmt.Errorf("%s.%s must be a string", label, key)
	}
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%s.%s must be a string", label, key)
	}
	return guard.SingleLine(value, label+"."+key)
}

func metadataNumber(raw any) (int64, bool) {
	switch value := raw.(type) {
	case int:
		return int64(value), true
	case int64:
		return value, true
	case float64:
		if value != float64(int64(value)) {
			return 0, false
		}
		return int64(value), true
	case json.Number:
		parsed, err := value.Int64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

// AssertMetadata validates a parsed metadata document.
func AssertMetadata(value any, label string) (Metadata, error) {
	record, ok := guard.IsRecord(value)
	if !ok {
		return Metadata{}, fmt.Errorf("%s is not an object", label)
	}
	packageName, err := metadataString(record, "package", label)
	if err != nil {
		return Metadata{}, err
	}
	if err := guard.SafeName(packageName, label+".package"); err != nil {
		return Metadata{}, err
	}
	version, err := metadataString(record, "version", label)
	if err != nil {
		return Metadata{}, err
	}
	if !guard.DebVersion.MatchString(version) {
		return Metadata{}, fmt.Errorf("Invalid %s.version: %s", label, version)
	}
	architecture, ok := arch.ArchitectureValue(record["architecture"])
	if !ok {
		return Metadata{}, fmt.Errorf("Invalid %s.architecture: %v", label, record["architecture"])
	}
	repositoryPath, err := metadataString(record, "repositoryPath", label)
	if err != nil {
		return Metadata{}, err
	}
	if repositoryPath == "" {
		return Metadata{}, fmt.Errorf("%s.repositoryPath must not be empty", label)
	}
	if !safeRepositoryPath(repositoryPath) {
		return Metadata{}, fmt.Errorf("Unsafe %s.repositoryPath: %s", label, repositoryPath)
	}
	sha256, err := metadataString(record, "sha256", label)
	if err != nil {
		return Metadata{}, err
	}
	if _, err := guard.SHA256Hex(sha256, label+".sha256"); err != nil {
		return Metadata{}, err
	}
	rawSize, ok := record["size"]
	sizeValue, numberOK := metadataNumber(rawSize)
	if !ok || !numberOK {
		return Metadata{}, fmt.Errorf("%s.size is not a sane byte count: %v", label, rawSize)
	}
	size, err := guard.PositiveSize(sizeValue, guard.MaxPayloadBytes, label+".size")
	if err != nil {
		return Metadata{}, err
	}
	repository, err := metadataString(record, "repository", label)
	if err != nil {
		return Metadata{}, err
	}
	if _, err := guard.AssertHTTPSURL(repository, label+".repository"); err != nil {
		return Metadata{}, err
	}
	rawPath, present := record["path"]
	if !present {
		return Metadata{}, fmt.Errorf("%s.path must be a string or null", label)
	}
	var path *string
	switch value := rawPath.(type) {
	case nil:
		path = nil
	case string:
		if _, err := guard.SingleLine(value, label+".path"); err != nil {
			return Metadata{}, err
		}
		path = &value
	default:
		return Metadata{}, fmt.Errorf("%s.path must be a string or null", label)
	}
	return Metadata{
		Package:        packageName,
		Version:        version,
		Architecture:   architecture,
		RepositoryPath: repositoryPath,
		SHA256:         sha256,
		Size:           size,
		Repository:     repository,
		Path:           path,
	}, nil
}

func MetadataURL(metadata Metadata) string {
	return metadata.Repository + "/" + metadata.RepositoryPath
}

func WriteMetadata(metadataPath string, metadata Metadata) error {
	var rawPath any
	if metadata.Path != nil {
		rawPath = *metadata.Path
	}
	if _, err := AssertMetadata(map[string]any{
		"package":        metadata.Package,
		"version":        metadata.Version,
		"architecture":   metadata.Architecture,
		"repositoryPath": metadata.RepositoryPath,
		"sha256":         metadata.SHA256,
		"size":           metadata.Size,
		"repository":     metadata.Repository,
		"path":           rawPath,
	}, "metadata"); err != nil {
		return err
	}
	data, err := jscompat.MarshalIndent(metadata)
	if err != nil {
		return err
	}
	return atomicfile.Write(metadataPath, data, 0o600)
}

func ReadMetadata(metadataPath string) (Metadata, error) {
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		return Metadata{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return Metadata{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return Metadata{}, fmt.Errorf("%s is not valid JSON: unexpected trailing data", metadataPath)
		}
		return Metadata{}, err
	}
	return AssertMetadata(value, metadataPath)
}

func safeRepositoryPath(value string) bool {
	if strings.HasPrefix(value, "/") || strings.ContainsAny(value, "?#\\") {
		return false
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded == "" || decoded == "." || decoded == ".." || strings.ContainsAny(decoded, "/\\") {
			return false
		}
	}
	return true
}

func ReadMetadataField(metadataPath, field string) (string, error) {
	metadata, err := ReadMetadata(metadataPath)
	if err != nil {
		return "", err
	}
	switch field {
	case "url":
		return MetadataURL(metadata), nil
	case "path":
		if metadata.Path != nil {
			return *metadata.Path, nil
		}
		return metadataPath, nil
	}
	switch field {
	case "package":
		return metadata.Package, nil
	case "version":
		return metadata.Version, nil
	case "architecture":
		return string(metadata.Architecture), nil
	case "repositoryPath":
		return metadata.RepositoryPath, nil
	case "sha256":
		return metadata.SHA256, nil
	case "size":
		return strconv.FormatInt(metadata.Size, 10), nil
	case "repository":
		return metadata.Repository, nil
	default:
		return "", fmt.Errorf("Unknown metadata field: %s", field)
	}
}
