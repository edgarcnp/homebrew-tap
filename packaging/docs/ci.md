# CI and workflows

## Dependency pinning

Renovate opens one reviewed PR per dependency (automerge off), with the
grouped rules in `renovate.json` for routine bumps:

| Dependency | Declared in | Manager |
| --- | --- | --- |
| Go toolchain | `packaging/scripts/install-go.sh` (`GO_VERSION`; checksums beside it) | regex custom manager (`golang-version`) |
| GitHub Actions | workflow `uses:` | github-actions (SHA re-pinned) |
| `Homebrew/actions` | workflow `uses:` (SHA plus CalVer comment) | regex custom manager (the built-in manager truncates the four-part CalVer tag) |
| Container images | workflow `container:`, including the nested matrix image, and the builder Dockerfile's `FROM` | docker (regex for the matrix) |
| Builder image (`tapbuild-base`) | `packaging/builder/pins.json` | pinned by the builder workflow's `pin` job, not Renovate |
| Runner labels | `runs-on:`, and the labels the build matrix bakes in | github-runners (regex for `packaging/internal/ci/matrix.go`) |
| actionlint, pkgforge `appimagetool` | workflow (actionlint: `ACTIONLINT_VERSION`; SHA-256 beside it), builder Dockerfile (appimagetool) | regex custom managers |
| `quick-sharun`, `get-debloated-pkgs` | `install-anylinux-tools.sh` | git-refs custom manager |

The inputs baked into the builder image — the `pkgforge-dev/archlinux` base,
the Go toolchain from `install-go.sh`, pkgforge `appimagetool`, and the
`Anylinux-AppImages` commit behind `quick-sharun`/`get-debloated-pkgs` — are
one Renovate group (`builder image`), matched by the files that trigger the
rebuild (`packaging/builder/Dockerfile`, `packaging/scripts/install-anylinux-tools.sh`
and `packaging/scripts/install-go.sh`), so a tool added to one joins the group
without a rule change. A merge touching any of them rebuilds and re-pins the
image, so a grouped PR produces one rebuild and one digest instead of one per
dependency. `groupSingleUpdates` keeps a lone member's
update on the same group branch, so a later update joins that open PR rather
than opening a second one. A major version still gets its own
`major-builder-image` PR (Renovate's `separateMajorMinor`), and vulnerability
fixes stay ungrouped because `vulnerabilityAlerts` sets `groupName` to null.
A `GitHub Actions` PR that updates an action used by `builder.yml` also
triggers one rebuild: the workflow file is itself a path trigger.

Casks are not Renovate's: versions and checksums are produced by this pipeline
through `tapbuild cask`.

Go and `actionlint` are the only tools with local SHA-256 pins: Go's digests
live beside `GO_VERSION` in `install-go.sh`, and actionlint's
`ACTIONLINT_SHA256` sits beside `ACTIONLINT_VERSION` in
`.github/workflows/tests.yml`. Renovate bumps the versions and its PR notes
require updating the digests from the release's checksums file in the same PR.
pkgforge `appimagetool` is downloaded from a URL addressed by the version
Renovate bumps and trusts whatever GitHub serves over HTTPS (pkgforge publishes
only b3sum sidecars, served from the same release as the binary, so they would
add no trust).

## Production gate

Unit tests do not exercise `quick-sharun`, `appimagetool` or a real AppImage
build.
A main push runs the fast `check-tools.sh` and test gates; the full
**Pipeline smoke (build only)** workflow is manual, because five AppImage builds
are expensive. Run it before releasing a change that touches the descriptor
schema, the staging stages, or the pack path. It builds one app per
artifact/payload family with `publish: false` and `force_build: true`:

- `vscode` — json-asset + tarball-tree
- `wfhelper` — github-release + appimage-tree
- `firefox` — mozilla-release + tarball-tree
- `little-genius` — avakot + deb-files
- `opencode-desktop` — update-manifest + deb-files

It creates no release and changes no cask. For a focused app check, dispatch
**Build AppImages** with that app, `publish: false`, `force_build: true`
(e.g. `wfhelper`). The test workflow also runs on the main push (including
`brew audit` and `check-tools.sh`); after both pass, run one real dispatch so
publish and pin-cask are exercised.

## Release cleanup

The publish job keeps only the newest three releases under the current
`tagPrefix`; it cannot see releases that a removed cask or a replacement
leaves under an old prefix. The manual **Clean up replaced cask releases**
workflow (`cleanup.yml`) reads every current AppImage descriptor's `tagPrefix`,
lists releases whose tag starts with none of them, and, with the `delete`
checkbox ticked, removes each release with its assets and tag; left unchecked,
it only lists them. Every release under a current prefix is left alone for the
publish prune.

A replacement therefore takes a new `tagPrefix`: the tap's Rune builds are
tagged `opencode-rune-v<version>`, outside the restored `opencode-desktop-v`
prefix, so the cleanup workflow removes that line instead of the publish prune
ranking it against the Electron builds. Run the workflow after the descriptor
change is on `main`; a dry run is the default.

## Tests and gates

The Go suite runs with `go test ./...` (from `packaging/`) and lives beside
the packages it covers as `*_test.go`. It covers the CLI contract, descriptors
and schema, artifact resolution and verification, the build stages, casks,
gates, reports, retry plans, releases, and the `internal/contract` workflow,
action and shell-script contracts (those build `tapbuild` in `TestMain` and need
`bash`). `gofmt -l .` and
`go vet ./...` are part of the same gate. The push/PR workflow's
`go-engine` job sets up the pinned toolchain through the caching
`setup-packaging` action and runs all three plus `go build ./cmd/tapbuild`.
The signature tests need `gpg`/`gpgv` (the `gnupg` package).

CI caches the extracted Go toolchain under `$RUNNER_TEMP/tapbuild-go-<version>`,
keyed by runner OS, architecture and the version in `packaging/go.mod`, so
`install-go.sh` skips the download on a cache hit. It also caches `GOCACHE`
under `$RUNNER_TEMP/tapbuild-gocache-<version>` with the same key, so later
jobs reuse the compiled Go packages. Only trusted refs and same-repository PRs
save either cache; fork PRs restore only. Container jobs whose image already
carries the matching Go toolchain bypass the toolchain cache.

`packaging/scripts/check-tools.sh` builds `packaging/bin/tapbuild` (unless
`TAPBUILD_BIN` names a binary) and runs `tapbuild check --all`: every descriptor, its CI
projection, the JSON Schema export and every cask, without a build.

`packaging/scripts/style.sh` runs `brew style` over the authored Ruby, shell
and workflow files. `scripts/check-style.sh` runs the full local gate —
shellcheck, the Go gates (requiring `go` on `PATH`), `check-tools.sh`, brew
style/audit and actionlint — the same set CI runs per PR and main push.
