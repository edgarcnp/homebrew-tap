package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/arch"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cask"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/cli"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/debversion"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/descriptor"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/gate"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/jsonx"
	"github.com/edgarcnp/homebrew-tap/packaging/internal/metadata"
)

func listAppsCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "list-apps",
		Summary: "List app ids that have a descriptor ([--json], [--kind appimage|font])",
		Options: map[string]cli.Option{
			"json": boolOpt(),
			"kind": stringOpt(),
			"repo": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			kind := ""
			if value, present := flags.OptStr("kind"); present {
				if value != "appimage" && value != "font" {
					return &cli.UsageError{Message: "--kind must be appimage or font: " + value}
				}
				kind = value
			}
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			apps := descriptor.ListApps(repo, kind)
			if apps == nil {
				apps = []string{}
			}
			if flags.Bool("json") {
				encoded, err := json.Marshal(apps)
				if err != nil {
					return err
				}
				fmt.Fprintf(stdout, "%s\n", encoded)
				return nil
			}
			for _, app := range apps {
				fmt.Fprintf(stdout, "%s\n", app)
			}
			return nil
		},
	}
}

func resolveAppCommand(stdout, stderr io.Writer) cli.Command {
	return cli.Command{
		Name:    "resolve-app",
		Summary: "Resolve an app name (id == cask token) to the app id (--name)",
		Options: map[string]cli.Option{
			"name": stringOpt(),
			"repo": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			name, err := flags.Str("name")
			if err != nil {
				return err
			}
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app := descriptor.ResolveApp(repo, name)
			if app == nil {
				fmt.Fprintf(stderr, "[ERROR] unknown app '%s' (known: %s)\n", name, strings.Join(descriptor.ListApps(repo, ""), ", "))
				return &cli.ReportedError{Code: 1}
			}
			fmt.Fprintf(stdout, "%s\n", *app)
			return nil
		},
	}
}

type orderedEntry struct {
	key   string
	value *orderedJSON
}

type orderedJSON struct {
	kind    byte
	scalar  any
	entries []orderedEntry
	items   []*orderedJSON
}

func parseOrderedJSON(decoder *json.Decoder) (*orderedJSON, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); ok {
		switch delim {
		case '{':
			node := &orderedJSON{kind: 'o'}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, fmt.Errorf("unexpected object key")
				}
				value, err := parseOrderedJSON(decoder)
				if err != nil {
					return nil, err
				}
				node.entries = append(node.entries, orderedEntry{key: key, value: value})
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return node, nil
		case '[':
			node := &orderedJSON{kind: 'a'}
			for decoder.More() {
				value, err := parseOrderedJSON(decoder)
				if err != nil {
					return nil, err
				}
				node.items = append(node.items, value)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return node, nil
		}
	}
	return &orderedJSON{kind: 's', scalar: token}, nil
}

func (node *orderedJSON) get(segment string) (*orderedJSON, bool) {
	switch node.kind {
	case 'o':
		for _, entry := range node.entries {
			if entry.key == segment {
				return entry.value, true
			}
		}
		return nil, false
	case 'a':
		index, err := strconv.Atoi(segment)
		if err != nil || index < 0 || index >= len(node.items) {
			return nil, false
		}
		return node.items[index], true
	default:
		return nil, false
	}
}

func (node *orderedJSON) MarshalJSON() ([]byte, error) {
	switch node.kind {
	case 'o':
		var buffer strings.Builder
		buffer.WriteByte('{')
		for index, entry := range node.entries {
			if index > 0 {
				buffer.WriteByte(',')
			}
			encodedKey, err := json.Marshal(entry.key)
			if err != nil {
				return nil, err
			}
			buffer.Write(encodedKey)
			buffer.WriteByte(':')
			encodedValue, err := entry.value.MarshalJSON()
			if err != nil {
				return nil, err
			}
			buffer.Write(encodedValue)
		}
		buffer.WriteByte('}')
		return []byte(buffer.String()), nil
	case 'a':
		var buffer strings.Builder
		buffer.WriteByte('[')
		for index, item := range node.items {
			if index > 0 {
				buffer.WriteByte(',')
			}
			encodedItem, err := item.MarshalJSON()
			if err != nil {
				return nil, err
			}
			buffer.Write(encodedItem)
		}
		buffer.WriteByte(']')
		return []byte(buffer.String()), nil
	default:
		return json.Marshal(node.scalar)
	}
}

func lookupField(descriptorValue *descriptor.Descriptor, field string) (*orderedJSON, bool) {
	compact, err := jsonx.MarshalJSONCompact(descriptorValue)
	if err != nil {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(compact))
	decoder.UseNumber()
	current, err := parseOrderedJSON(decoder)
	if err != nil {
		return nil, false
	}
	for _, segment := range strings.Split(field, ".") {
		next, ok := current.get(segment)
		if !ok {
			return nil, false
		}
		current = next
	}
	if current.kind == 's' && current.scalar == nil {
		return nil, false
	}
	return current, true
}

func descriptorCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "descriptor",
		Summary: "Print a validated descriptor, or one dotted field (--app, [--field])",
		Options: map[string]cli.Option{
			"app":         stringOpt(),
			"field":       stringOpt(),
			"failure-out": stringOpt(),
			"repo":        stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app, err := flags.Str("app")
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadDescriptor(repo, app)
			if err != nil {
				return err
			}
			field, hasField := flags.OptStr("field")
			if !hasField {
				pretty, err := descriptor.MarshalPretty(loaded)
				if err != nil {
					return err
				}
				stdout.Write(pretty)
				return nil
			}
			value, ok := lookupField(loaded, field)
			if !ok {
				return &cli.UsageError{Message: "Descriptor has no field " + field}
			}
			var rendered string
			if value.kind == 's' {
				switch typed := value.scalar.(type) {
				case string:
					rendered = typed
				case bool:
					rendered = strconv.FormatBool(typed)
				case json.Number:
					rendered = typed.String()
				default:
					encoded, err := json.Marshal(typed)
					if err != nil {
						return err
					}
					rendered = string(encoded)
				}
			} else {
				encoded, err := value.MarshalJSON()
				if err != nil {
					return err
				}
				rendered = string(encoded)
			}
			fmt.Fprintf(stdout, "%s\n", rendered)
			return nil
		},
	}
}

func descriptorSchemaCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "descriptor-schema",
		Summary: "Print the JSON Schema for app.json (editor validation)",
		Options: map[string]cli.Option{},
		Run: func(flags *cli.Flags, positionals []string) error {
			pretty, err := descriptor.MarshalPretty(descriptor.DescriptorJSONSchema())
			if err != nil {
				return err
			}
			stdout.Write(pretty)
			return nil
		},
	}
}

func descriptorEnvCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "descriptor-env",
		Summary: "Emit KEY=VALUE lines for $GITHUB_ENV or $GITHUB_OUTPUT (--app, [--format])",
		Options: map[string]cli.Option{
			"app":         stringOpt(),
			"format":      stringOpt(),
			"failure-out": stringOpt(),
			"repo":        stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			format := "env"
			if value, present := flags.OptStr("format"); present {
				if value != "env" && value != "output" {
					return &cli.UsageError{Message: "--format must be env or output"}
				}
				format = value
			}
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app, err := flags.Str("app")
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			for _, line := range descriptor.DescriptorLines(loaded, format) {
				fmt.Fprintf(stdout, "%s\n", line)
			}
			return nil
		},
	}
}

func metadataCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "metadata",
		Summary: "Read a field from a metadata document (--file, --field)",
		Options: map[string]cli.Option{
			"file":  stringOpt(),
			"field": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			file, err := flags.Str("file")
			if err != nil {
				return err
			}
			field, err := flags.Str("field")
			if err != nil {
				return err
			}
			value, err := metadata.ReadMetadataField(file, field)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s\n", value)
			return nil
		},
	}
}

func gateCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "gate",
		Summary: "Print the cask gate decision (--app, --requested-version V, [--artifact-version V], [--release-exists], [--force], [--tap])",
		Options: map[string]cli.Option{
			"app":               stringOpt(),
			"tap":               stringOpt(),
			"requested-version": stringOpt(),
			"artifact-version":  stringOpt(),
			"release-exists":    boolOpt(),
			"force":             boolOpt(),
			"repo":              stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			repo, err := repoFor(flags)
			if err != nil {
				return err
			}
			app, err := flags.Str("app")
			if err != nil {
				return err
			}
			loaded, err := descriptor.LoadAppImageDescriptor(repo, app)
			if err != nil {
				return err
			}
			state, err := cask.ReadCaskFile(caskFileFor(flags, repo, &descriptor.Descriptor{Kind: descriptor.KindAppImage, AppImage: loaded}))
			if err != nil {
				return err
			}
			requested, err := flags.Str("requested-version")
			if err != nil {
				return err
			}
			var artifact *string
			if value, present := flags.OptStr("artifact-version"); present {
				artifact = &value
			}
			decision := gate.PlanGate(gate.GateInput{
				CaskVersion:      state.Version,
				RequestedVersion: requested,
				ArtifactVersion:  artifact,
				ReleaseExists:    flags.Bool("release-exists"),
				Force:            flags.Bool("force"),
			})
			lines := []string{
				"cask_version=" + state.Version,
				"action=" + string(decision.Action),
				"reason=" + decision.Reason,
				"not_ready=" + strconv.FormatBool(decision.ReasonCode == "not-ready"),
				"skipped=" + strconv.FormatBool(decision.Action == gate.ActionSkip),
				"repair_cask=" + strconv.FormatBool(decision.Action == gate.ActionRepairCask),
			}
			for _, line := range lines {
				fmt.Fprintf(stdout, "%s\n", line)
			}
			return nil
		},
	}
}

func archCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:    "arch",
		Summary: "Map an arch spelling to \"<deb-arch> <appimage-arch>\" (--arch amd64|arm64|x86_64|aarch64)",
		Options: map[string]cli.Option{
			"arch": stringOpt(),
		},
		Run: func(flags *cli.Flags, positionals []string) error {
			raw, err := flags.Str("arch")
			if err != nil {
				return err
			}
			architecture, err := arch.ResolveArchitecture(raw)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s %s\n", architecture, arch.AppImageArch[architecture])
			return nil
		},
	}
}

func versionCompareCommand(stdout io.Writer) cli.Command {
	return cli.Command{
		Name:        "version-compare",
		Summary:     "Compare two Debian versions (-1|0|1), or sort them with --sort",
		Options:     map[string]cli.Option{"sort": boolOpt()},
		Positionals: true,
		Run: func(flags *cli.Flags, positionals []string) error {
			if flags.Bool("sort") {
				if len(positionals) == 0 {
					return &cli.UsageError{Message: "version-compare --sort needs at least one version"}
				}
				sorted, err := debversion.SortDebVersions(positionals)
				if err != nil {
					return err
				}
				for _, version := range sorted {
					fmt.Fprintf(stdout, "%s\n", version)
				}
				return nil
			}
			if len(positionals) < 2 {
				return &cli.UsageError{Message: "version-compare needs two version arguments"}
			}
			order, err := debversion.CompareDebVersions(positionals[0], positionals[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%d\n", int(order))
			return nil
		},
	}
}
