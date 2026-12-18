# AppImage packaging

Build tooling for this tap's casks. One pipeline serves every app: what differs
between apps is **data** (`apps/<app>/app.json`), not a forked script. A
descriptor is one of two kinds: `appimage` (the default, an upstream package
this tap repacks into an AppImage) or `font` (a cask that installs an upstream
font archive itself, with no build at all).

The packaging engine is a Go binary, `tapbuild`, built from `packaging/cmd/tapbuild` by
`packaging/scripts/setup-tapbuild.sh` (which downloads the pinned toolchain through
`packaging/scripts/install-go.sh` when Go is not already on `PATH`). The
descriptor schema is Go types in `packaging/internal/descriptor`, and the JSON
Schema is generated from them. Workflows, repository scripts and the app
`build.sh` shims call the Go binary.

## Layout

```
packaging/
  apps/<app>/app.json      descriptor: the single source of truth for one app
  apps/<app>/build.sh      shim -> TAPBUILD_BIN build --app <app>
  apps/<app>/templates/    desktop entry (+ runtime hook)
  apps/<app>/assets/       pinned signing key material
  fonts/<app>/app.json     descriptor for a font app: no build, no AppDir
  bin/tapbuild             built Go binary (gitignored)
  cmd/tapbuild/main.go     Go CLI entry point
  internal/cli/            command registry, typed flag parser, failure policy
  internal/commands/       thin CLI adapters, command table and failure
                           classification
  internal/arch/           AppImage and Homebrew architecture tables
  internal/debversion/     Debian version parsing, ordering and sorting
  internal/metadata/       metadata.json validation, read and write
  internal/guard/          path, host, pattern and input guards
  internal/orderedjson/    ordered JSON parsing, encoding and lookup
  internal/jscompat/       JavaScript-compatible JSON wire helpers
  internal/atomicfile/     atomic file writes
  internal/repo/           repository root discovery and layout paths
  internal/placeholder/    placeholder substitution
  internal/descriptor/     app.json types, validation, loading, JSON Schema,
                           CI projection
  internal/artifact/       resolver interface, HTTP client, verification,
                           one module per artifact kind
  internal/build/          the Go AppImage build pipeline
  internal/cask/           cask parse, read, update and check
  internal/desktop/        installed desktop-entry check
  internal/gate/           cask gate decision
  internal/report/         failure registry, run records, fragments, redaction
  internal/retry/          retry-plan construction
  internal/release/        release notes, prune and cleanup plans
  internal/ci/             workflow-facing plan, matrix, source, detect,
                           report, rollback and builder-image pin/verify
                           logic
  internal/contract/       contract tests for workflows, actions and shell
                           scripts
  internal/testutil/       shared test helpers for repo root and fixtures
  builder/Dockerfile       the pinned Arch builder image
  builder/pins.json        the image refs the build workflow reads
  docs/                    focused guides: descriptor, build, cli, ci
  scripts/                 repo tooling: install-go.sh, setup-tapbuild.sh,
                           check-tools.sh, check-style.sh, style.sh,
                           install-anylinux-tools.sh
```

`internal/` is a library with no import-time side effects; `internal/commands`
holds the thin CLI adapters and command table. The folders group by role, not
file kind — the shared primitives (`arch`, `debversion`, `metadata`, `guard`,
`orderedjson`, `jscompat`, `atomicfile`, `repo`, `placeholder`) know nothing about a cask,
`descriptor/` owns the `app.json` types and invariants, `build/` implements the
descriptor-driven build steps, `artifact/` resolves upstream sources. Go tests
live beside each package as `*_test.go`; `internal/contract` holds the
workflow, action and shell-script contract tests, and `internal/testutil` holds
shared fixture helpers.

`packaging/internal/descriptor/` is the single source of truth for the
descriptor: its Go types are both the validator and the source of the JSON
Schema. Validation checks the shape (including unknown-field rejection) and
then a semantic pass for path containment, cross-field identity,
artifact/payload compatibility and the single-line rules. `tapbuild descriptor-schema` renders that schema as JSON
Schema for editors.

The artifact resolvers share one download path (`internal/artifact/`) and one
GitHub API client, so a resolver only supplies its URL, expected content and
hosts. Shared regexes, the arch table and name templating live in
`internal/guard/`, `internal/arch/` and `internal/placeholder/`.
`watch` lives only in the descriptor: the API reads it for the version, and the
tap never resolves "the newest".

## Documentation

- [`docs/descriptor.md`](docs/descriptor.md) — descriptor fields, artifact
  kinds, adding an app, and font apps.
- [`docs/build.md`](docs/build.md) — pipeline stages, build model,
  verification model and local runs.
- [`docs/cli.md`](docs/cli.md) — the `tapbuild` CLI and the run-record contract.
- [`docs/ci.md`](docs/ci.md) — dependency pinning, production gate, release
  cleanup, tests and gates.
- [`CONTRACTS.md`](CONTRACTS.md) — external contracts the CLI, records and
  workflows preserve.
