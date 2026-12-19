package artifact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jscompat"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
)

// ResolveRequest is one artifact resolution request.
type ResolveRequest struct {
	Architecture     arch.Architecture
	RequestedVersion string
	AllowPrerelease  bool
	OutputDir        string
	MetadataPath     string
	MetadataOnly     bool
	Token            string
	RepoRoot         string
}

// ResolvedOutput is the prepared output directory and metadata path.
type ResolvedOutput struct {
	OutputDir    string
	MetadataPath string
}

// ResolveStatus is ready or not-ready.
type ResolveStatus string

const (
	StatusReady    ResolveStatus = "ready"
	StatusNotReady ResolveStatus = "not-ready"
)

// ResolveOutcome is either the resolved metadata or the not-ready detail.
type ResolveOutcome struct {
	Status   ResolveStatus
	Metadata metadata.Metadata
	Detail   string
}

// Ready builds a ready outcome.
func Ready(metadata metadata.Metadata) ResolveOutcome {
	return ResolveOutcome{Status: StatusReady, Metadata: metadata}
}

// NotReady builds a not-ready outcome.
func NotReady(detail string) ResolveOutcome {
	return ResolveOutcome{Status: StatusNotReady, Detail: detail}
}

// IsNotFound reports whether an error is an HTTP 404.
func IsNotFound(err error) bool {
	var statusErr *HTTPStatusError
	return errors.As(err, &statusErr) && statusErr.Status == 404
}

// PrepareOutput validates the request and creates the output directory with
// metadata containment.
func PrepareOutput(request ResolveRequest) (ResolvedOutput, error) {
	if _, ok := arch.ArchitectureValue(request.Architecture); !ok {
		return ResolvedOutput{}, fmt.Errorf("Unsupported architecture: %s", request.Architecture)
	}
	outputDir, err := filepath.Abs(request.OutputDir)
	if err != nil {
		return ResolvedOutput{}, err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return ResolvedOutput{}, err
	}
	metadataPath, err := guard.Inside(request.MetadataPath, outputDir, "metadataPath")
	if err != nil {
		return ResolvedOutput{}, err
	}
	return ResolvedOutput{OutputDir: outputDir, MetadataPath: metadataPath}, nil
}

func parseJSONBytes(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("unexpected trailing data")
		}
		return nil, err
	}
	return value, nil
}

func jsString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case json.Number:
		return typed.String()
	case float64:
		return fmt.Sprintf("%g", typed)
	default:
		return fmt.Sprintf("%v", typed)
	}
}

func numberToInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || !jscompat.IsSafeInteger(parsed) {
			return 0, false
		}
		return parsed, true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed || math.Abs(typed) >= 1<<53 {
			return 0, false
		}
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		if !jscompat.IsSafeInteger(typed) {
			return 0, false
		}
		return typed, true
	default:
		return 0, false
	}
}

func positiveSizeValue(value any, max int64, label string) (int64, error) {
	size, ok := numberToInt64(value)
	if !ok || size <= 0 || size > max {
		return 0, fmt.Errorf("%s is not a sane byte count: %s", label, jsString(value))
	}
	return size, nil
}

func jsExtname(pathname string) string {
	base := path.Base(pathname)
	ext := path.Ext(pathname)
	if ext == base && strings.HasPrefix(base, ".") {
		return ""
	}
	return ext
}

// assetExtension preserves compound tarball extensions instead of only the
// final dotted suffix.
func assetExtension(pathname string) string {
	for _, suffix := range []string{".tar.gz", ".tar.xz", ".tar.zst"} {
		if strings.HasSuffix(pathname, suffix) {
			return suffix
		}
	}
	return jsExtname(pathname)
}

func makeMetadata(packageName, version string, architecture arch.Architecture, repositoryPath, sha256 string, size int64, repository string, path *string) metadata.Metadata {
	return metadata.Metadata{
		Package:        packageName,
		Version:        version,
		Architecture:   architecture,
		RepositoryPath: repositoryPath,
		SHA256:         sha256,
		Size:           size,
		Repository:     repository,
		Path:           path,
	}
}
