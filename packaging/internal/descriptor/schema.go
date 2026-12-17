package descriptor

import (
	"regexp"
	"strings"
	"sync"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/guard"
)

// SchemaKind is the small schema DSL node kind.
type SchemaKind string

const (
	schemaString  SchemaKind = "string"
	schemaBoolean SchemaKind = "boolean"
	schemaArray   SchemaKind = "array"
	schemaObject  SchemaKind = "object"
	schemaRecord  SchemaKind = "record"
	schemaEnum    SchemaKind = "enum"
	schemaLiteral SchemaKind = "literal"
	schemaUnion   SchemaKind = "union"
	schemaOneOf   SchemaKind = "oneOf"
)

// Field is one object property.
type Field struct {
	Name     string
	Schema   *Schema
	Optional bool
}

// Schema is a small descriptor-schema node used for validation and JSON Schema.
type Schema struct {
	Kind           SchemaKind
	MinLength      int
	Pattern        string
	PatternMessage string
	compiled       *regexp.Regexp
	Enum           []string
	Literal        string
	MinItems       int
	Items          *Schema
	Fields         []Field
	Value          *Schema
	Options        []*Schema
	Branches       []*Schema
	Discriminator  string
	KeyPattern     string
	keyCompiled    *regexp.Regexp
	Default        any
	HasDefault     bool
}

const (
	patternSingleLine          = "^[^\\r\\n\\u0000]+$"
	patternAppID               = "^[a-z0-9][a-z0-9-]{0,63}$"
	patternSafeReference       = "^[A-Za-z0-9][A-Za-z0-9._+-]*$"
	patternOwner               = "^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$"
	patternOwnerRepo           = "^[A-Za-z0-9_.-]+\\/[A-Za-z0-9_.-]+$"
	patternGitHubAPIRepository = "^https:\\/\\/api\\.github\\.com\\/repos\\/[A-Za-z0-9_.-]+\\/[A-Za-z0-9_.-]+$"
	patternHost                = "^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$"
	patternFingerprint         = "^[0-9A-Fa-f]{40}$"
	patternDottedField         = "^[A-Za-z0-9_-]+(?:[.][A-Za-z0-9_-]+)*$"
	patternPayloadEntry        = "^[A-Za-z0-9._+-]+$"
	patternArchPackage         = "^[a-z0-9][a-z0-9@._+-]*$"
	patternIconSize            = "^(?:[0-9]+x[0-9]+|scalable)$"
)

func translateJSRegex(pattern string) string {
	translated := strings.ReplaceAll(pattern, "\\/", "/")
	translated = strings.ReplaceAll(translated, "\\u0000", "\\x00")
	return translated
}

func stringSchema(minLength int, pattern, message string) *Schema {
	s := &Schema{Kind: schemaString, MinLength: minLength, Pattern: pattern, PatternMessage: message}
	if pattern != "" {
		s.compiled = regexp.MustCompile(translateJSRegex(pattern))
	}
	return s
}

func nonEmptyString() *Schema     { return stringSchema(1, patternSingleLine, "must be a single line") }
func relativePathSchema() *Schema { return nonEmptyString() }
func httpsURLSchema() *Schema     { return nonEmptyString() }
func appIDSchema() *Schema        { return stringSchema(0, patternAppID, "must be a lowercase app id") }
func safeReferenceSchema() *Schema {
	return stringSchema(0, patternSafeReference, "must be a safe reference")
}
func ownerSchema() *Schema     { return stringSchema(0, patternOwner, "must be a GitHub owner") }
func ownerRepoSchema() *Schema { return stringSchema(0, patternOwnerRepo, "must be owner/repo") }
func githubAPIRepositorySchema() *Schema {
	return stringSchema(0, patternGitHubAPIRepository, "must be a GitHub API repository URL")
}
func hostSchema() *Schema { return stringSchema(0, patternHost, "must be a hostname without a port") }
func fingerprintSchema() *Schema {
	return stringSchema(0, patternFingerprint, "must be a 40-character GPG fingerprint")
}
func dottedFieldSchema() *Schema {
	return stringSchema(0, patternDottedField, "must be a dotted field path")
}
func payloadEntrySchema() *Schema {
	return stringSchema(0, patternPayloadEntry, "must be a top-level payload entry name")
}
func archPackageSchema() *Schema {
	return stringSchema(0, patternArchPackage, "must be an Arch package name")
}
func iconSizeSchema() *Schema {
	return stringSchema(0, patternIconSize, "must be a WxH size or scalable")
}

func booleanSchema() *Schema              { return &Schema{Kind: schemaBoolean} }
func literalSchema(value string) *Schema  { return &Schema{Kind: schemaLiteral, Literal: value} }
func enumSchema(values ...string) *Schema { return &Schema{Kind: schemaEnum, Enum: values} }
func arraySchema(items *Schema, minItems int) *Schema {
	return &Schema{Kind: schemaArray, Items: items, MinItems: minItems}
}
func objectSchema(fields ...Field) *Schema {
	return &Schema{Kind: schemaObject, Fields: fields}
}
func recordSchema(value *Schema, keyPattern string) *Schema {
	record := &Schema{Kind: schemaRecord, Value: value, KeyPattern: keyPattern}
	if keyPattern != "" {
		record.keyCompiled = regexp.MustCompile(translateJSRegex(keyPattern))
	}
	return record
}
func unionSchema(options ...*Schema) *Schema { return &Schema{Kind: schemaUnion, Options: options} }
func oneOfSchema(discriminator string, branches ...*Schema) *Schema {
	return &Schema{Kind: schemaOneOf, Discriminator: discriminator, Branches: branches}
}
func req(name string, s *Schema) Field { return Field{Name: name, Schema: s} }
func opt(name string, s *Schema) Field { return Field{Name: name, Schema: s, Optional: true} }
func withDefault(s *Schema, value any) *Schema {
	s.Default = value
	s.HasDefault = true
	return s
}

func githubReleaseArtifactSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("github-release")),
		req("repository", githubAPIRepositorySchema()),
		req("assetNameTemplate", nonEmptyString()),
		req("tagPrefix", safeReferenceSchema()),
		req("packageName", safeReferenceSchema()),
	)
}

func jsonAssetArtifactSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("json-asset")),
		req("url", httpsURLSchema()),
		req("downloadHosts", arraySchema(hostSchema(), 1)),
		req("urlField", dottedFieldSchema()),
		req("sha256Field", dottedFieldSchema()),
		req("versionField", dottedFieldSchema()),
		req("packageName", safeReferenceSchema()),
	)
}

func mozillaReleaseArtifactSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("mozilla-release")),
		req("urlTemplate", httpsURLSchema()),
		req("signatureTemplate", nonEmptyString()),
		req("packageName", safeReferenceSchema()),
		req("fingerprint", fingerprintSchema()),
		req("keyPath", relativePathSchema()),
	)
}

func updateManifestArtifactSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("update-manifest")),
		req("repository", httpsURLSchema()),
		req("packageName", safeReferenceSchema()),
		req("assetTemplate", nonEmptyString()),
		req("downloadHosts", arraySchema(hostSchema(), 1)),
	)
}

func avakotArtifactSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("avakot")),
		req("repository", httpsURLSchema()),
		req("packageName", safeReferenceSchema()),
		req("assetTemplate", nonEmptyString()),
		req("downloadHosts", arraySchema(hostSchema(), 1)),
	)
}

func artifactUnionSchema() *Schema {
	return oneOfSchema("kind",
		githubReleaseArtifactSchema(),
		jsonAssetArtifactSchema(),
		mozillaReleaseArtifactSchema(),
		updateManifestArtifactSchema(),
		avakotArtifactSchema(),
	)
}

func debTreePayloadSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("deb-tree")),
		req("tree", relativePathSchema()),
	)
}

func debFilesTreeSchema() *Schema {
	return objectSchema(
		req("source", relativePathSchema()),
		req("target", relativePathSchema()),
	)
}

func debFilesPayloadSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("deb-files")),
		req("files", arraySchema(relativePathSchema(), 1)),
		opt("trees", arraySchema(debFilesTreeSchema(), 1)),
	)
}

func appImageTreePayloadSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("appimage-tree")),
		opt("rename", recordSchema(relativePathSchema(), guard.SafeIdentifierPattern)),
		opt("exclude", arraySchema(nonEmptyString(), 0)),
		opt("moveUsrToRoot", booleanSchema()),
	)
}

func tarballTreePayloadSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("tarball-tree")),
		opt("root", relativePathSchema()),
		opt("target", enumSchema("root", "bin")),
		opt("exclude", arraySchema(nonEmptyString(), 0)),
	)
}

func fontFilesPayloadSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("font-files")),
		req("files", arraySchema(payloadEntrySchema(), 1)),
	)
}

func payloadUnionSchema() *Schema {
	return oneOfSchema("kind",
		debTreePayloadSchema(),
		debFilesPayloadSchema(),
		appImageTreePayloadSchema(),
		tarballTreePayloadSchema(),
		fontFilesPayloadSchema(),
	)
}

func watchSchema() *Schema {
	return objectSchema(
		req("feedUrl", httpsURLSchema()),
		req("versionPattern", nonEmptyString()),
		opt("skipPattern", nonEmptyString()),
		opt("repo", ownerRepoSchema()),
		req("format", enumSchema("atom", "json", "github-release")),
		opt("versionField", dottedFieldSchema()),
	)
}

func iconSchema() *Schema {
	return objectSchema(
		req("source", relativePathSchema()),
		req("size", iconSizeSchema()),
		opt("base", enumSchema("payload", "app")),
	)
}

func caskDesktopEntrySchema() *Schema {
	return objectSchema(
		req("from", relativePathSchema()),
		req("exec", nonEmptyString()),
	)
}

func extraFileSchema() *Schema {
	return objectSchema(
		req("source", relativePathSchema()),
		req("target", relativePathSchema()),
	)
}

func appDirLinkSchema() *Schema {
	return objectSchema(
		req("link", relativePathSchema()),
		req("target", relativePathSchema()),
	)
}

func smokeSchema() *Schema {
	return objectSchema(
		opt("ignoreDefunct", arraySchema(&Schema{Kind: schemaString}, 0)),
	)
}

func endpointPatchSchema() *Schema {
	return objectSchema(
		req("from", nonEmptyString()),
		req("textReplacement", nonEmptyString()),
		req("binaryReplacement", nonEmptyString()),
		req("targets", unionSchema(literalSchema("all"), arraySchema(relativePathSchema(), 1))),
	)
}

func jsonKeyRemovalSchema() *Schema {
	return objectSchema(
		req("file", relativePathSchema()),
		req("keys", arraySchema(nonEmptyString(), 1)),
	)
}

func feedRemovalSchema() *Schema {
	return objectSchema(
		req("paths", arraySchema(relativePathSchema(), 1)),
		req("required", booleanSchema()),
	)
}

func residualScanSchema() *Schema {
	return objectSchema(
		req("patterns", arraySchema(nonEmptyString(), 1)),
		req("severity", enumSchema("error", "warning")),
	)
}

func updaterSchema() *Schema {
	return objectSchema(
		opt("removeJsonKeys", jsonKeyRemovalSchema()),
		opt("patchEndpoint", endpointPatchSchema()),
		opt("removeFeed", feedRemovalSchema()),
		opt("env", recordSchema(&Schema{Kind: schemaString}, "^[A-Z][A-Z0-9_]*$")),
		opt("hook", relativePathSchema()),
		opt("residualScan", residualScanSchema()),
	)
}

func quickSharunSchema() *Schema {
	return objectSchema(
		opt("hooks", arraySchema(&Schema{Kind: schemaString}, 0)),
		opt("libraries", arraySchema(nonEmptyString(), 0)),
		opt("targets", arraySchema(relativePathSchema(), 1)),
		opt("env", recordSchema(&Schema{Kind: schemaString}, "^[A-Z][A-Z0-9_]*$")),
	)
}

func appImageDescriptorSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("appimage")),
		req("id", appIDSchema()),
		req("appName", nonEmptyString()),
		req("displayName", nonEmptyString()),
		req("comment", nonEmptyString()),
		opt("desktopId", appIDSchema()),
		req("cask", appIDSchema()),
		opt("watch", watchSchema()),
		req("assetPrefix", appIDSchema()),
		req("tagPrefix", safeReferenceSchema()),
		req("sourceRepo", ownerRepoSchema()),
		req("sourceOwner", ownerSchema()),
		req("sourceDir", relativePathSchema()),
		req("buildCommand", nonEmptyString()),
		req("debloatArgs", nonEmptyString()),
		opt("buildPackages", arraySchema(archPackageSchema(), 0)),
		opt("architectures", arraySchema(enumSchema("amd64", "arm64"), 1)),
		req("binaryTargets", arraySchema(safeReferenceSchema(), 1)),
		opt("hostHelpers", arraySchema(relativePathSchema(), 1)),
		req("artifact", artifactUnionSchema()),
		req("payload", payloadUnionSchema()),
		req("icon", iconSchema()),
		req("desktopTemplate", relativePathSchema()),
		opt("caskDesktopEntry", caskDesktopEntrySchema()),
		opt("extraFiles", arraySchema(extraFileSchema(), 1)),
		opt("appDirLinks", arraySchema(appDirLinkSchema(), 1)),
		opt("smoke", smokeSchema()),
		req("waylandOnly", withDefault(booleanSchema(), true)),
		opt("waylandBackend", enumSchema("auto", "gdk", "electron", "moz")),
		opt("updater", updaterSchema()),
		opt("quickSharun", quickSharunSchema()),
	)
}

func fontDescriptorSchema() *Schema {
	return objectSchema(
		req("kind", literalSchema("font")),
		req("id", appIDSchema()),
		req("cask", appIDSchema()),
		req("appName", nonEmptyString()),
		req("homepage", httpsURLSchema()),
		req("channel", withDefault(enumSchema("stable", "prerelease"), "stable")),
		req("artifact", githubReleaseArtifactSchema()),
		req("payload", fontFilesPayloadSchema()),
	)
}

var cachedAppDescriptorSchema = sync.OnceValue(func() *Schema {
	return oneOfSchema("kind", appImageDescriptorSchema(), fontDescriptorSchema())
})

// appDescriptorSchema is the whole descriptor schema.
func appDescriptorSchema() *Schema {
	return cachedAppDescriptorSchema()
}
