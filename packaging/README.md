# AppImage packaging

Build tooling for this tap's casks. One pipeline serves every app: what differs
between apps is **data** (`apps/<app>/app.json`), not a forked script. A
descriptor is one of two kinds: `appimage` (the default, an upstream package
this tap repacks into an AppImage) or `font` (a cask that installs an upstream
font archive itself, with no build at all).

The packaging engine is a Go binary, `fbr`, built from `packaging/cmd/fbr` by
`packaging/scripts/setup-fbr.sh` (which downloads the pinned toolchain through
`packaging/scripts/install-go.sh` when Go is not already on `PATH`). The
descriptor schema is Go types in `packaging/internal/descriptor`, and the JSON
Schema is generated from them. Workflows, repository scripts and the app
`build.sh` shims call the Go binary.

## Layout

```
packaging/
  apps/<app>/app.json      descriptor: the single source of truth for one app
  apps/<app>/build.sh      shim -> FBR_BIN build --app <app>
  apps/<app>/templates/    desktop entry (+ runtime hook)
  apps/<app>/assets/       pinned signing key material
  fonts/<app>/app.json     descriptor for a font app: no build, no AppDir
  bin/fbr                  built Go binary (gitignored)
  cmd/fbr/main.go          Go CLI entry point
  internal/cli/            command registry, typed flag parser, failure policy
  internal/commands/       thin CLI adapters, command table and failure
                           classification
  internal/arch/           AppImage and Homebrew architecture tables
  internal/debversion/     Debian version parsing, ordering and sorting
  internal/metadata/       metadata.json validation, read and write
  internal/guard/          path, host, pattern and input guards
  internal/jsonx/          ordered JSON parsing/encoding and marshal helpers
  internal/fsutil/         atomic file writes
  internal/repo/           repository root discovery and layout paths
  internal/template/       placeholder substitution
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
  scripts/                 repo tooling: install-go.sh, setup-fbr.sh,
                           check-tools.sh, check-style.sh, style.sh,
                           install-anylinux-tools.sh
```

`internal/` is a library with no import-time side effects; `internal/commands`
holds the thin CLI adapters and command table. The folders group by role, not
file kind — the shared primitives (`arch`, `debversion`, `metadata`, `guard`,
`jsonx`, `fsutil`, `repo`, `template`) know nothing about a cask,
`descriptor/` owns the `app.json` types and invariants, `build/` implements the
descriptor-driven build steps, `artifact/` resolves upstream sources. Go tests
live beside each package as `*_test.go`; `internal/contract` holds the
workflow, action and shell-script contract tests, and `internal/testutil` holds
shared fixture helpers.

`packaging/internal/descriptor/` is the single source of truth for the
descriptor: its Go types are both the validator and the source of the JSON
Schema. Validation checks the shape (including unknown-field rejection) and
then a semantic pass for path containment, cross-field identity,
artifact/payload compatibility and the single-line rules. `fbr descriptor-schema` renders that schema as JSON
Schema for editors.

The artifact resolvers share one download path (`internal/artifact/`) and one
GitHub API client, so a resolver only supplies its URL, expected content and
hosts. Shared regexes, the arch table and name templating live in
`internal/guard/`, `internal/arch/` and `internal/template/`.
`watch` lives only in the descriptor: the API reads it for the version, and the
tap never resolves "the newest".

## Pipeline stages

The Go pipeline (`fbr build --app <app>`, invoked by the `apps/<app>/build.sh` shim) runs:

1. **init** — load and validate the descriptor, resolve the architecture
   (`TARGET_ARCH` → `amd64`/`arm64` + the AppImage arch), set up the scratch and
   AppDir directories with path guards.
2. **resolve** — `fbr resolve` asks the app's artifact for the **requested
   version's** payload URL, size and SHA-256, and writes `metadata.json`. The
   requested version is the API's dispatched version, or the cask pin for a
   manual run; a missing artifact is a typed not-ready (CLI exit 8), not a
   fallback to another release.
3. **extract** — `dpkg-deb -x` for `.deb` payloads (with an arch assertion), the
   upstream AppImage's own `--appimage-extract` (no FUSE needed), or `tar` for
   an application tarball (`.tar.gz`, `.tar.xz`, `.tar.zst`).
4. **stage** — descriptor-driven staging into `AppDir/bin` (a payload tree, a
   list of binaries, an AppImage tree with renames/excludes, or a tarball's
   `root`/`target`).
5. **neutralize** — `fbr neutralize` disables the app's own updater, then
   asserts no updater endpoint survived.
6. **render + icon** — `fbr render-desktop` (literal substitution, no `sed`)
   writes the entry at the AppDir root under the launcher name (`desktopId`,
   else the cask token) and the pipeline copies it to
   `share/applications/<launcher>.desktop`; the descriptor's icon goes into the
   hicolor tree. The root name is the one that reaches a user: Homebrew's
   `app_image` artifact installs every root `*.desktop`, so a second name there
   is a second launcher.
7. **pack** — `quick-sharun` (generates AppRun, bundles the runtime closure
   including glibc and ld-linux), sidecar reconciliation, the bundled-loader
   shim for a bundle's `libexec/` binaries, `fbr finalize` (AppDir `.env` +
   runtime hook), the descriptor's `appDirLinks`, pkgforge `appimagetool`, the
   desktop-entry gate (the packed image's root must carry
   `<launcher>.desktop` and nothing else), then the smoke test. A closure that
   needs a soname the build environment does not carry aborts as
   `MISSING_PAYLOAD_LIB`, and the record names the sonames it could not resolve.

## Descriptor

`apps/<app>/app.json` is the single source of truth for an AppImage app and
`fonts/<app>/app.json` for a font one. Which directory it sits in **is** its
kind: the two roots hold `kind: "appimage"` and `kind: "font"` respectively,
and a descriptor whose `kind` disagrees with its directory is refused at load
time. That is why the build matrix, the dispatch plan and every build-scoped
step can select what they understand by directory alone, with no JSON read and
no chance of a font reaching a release.

`<app>` is the app id and must equal `id`, `cask` and — for an AppImage app —
`assetPrefix`, one name end to end. An app id is the API's app id too: lowercase
alphanumeric or `-`, starting with an alphanumeric, at most 64 characters
(`^[a-z0-9][a-z0-9-]{0,63}$`). The API's
discovery skips app directories that do not match, and it answers 422 for a run
record whose `app` does not — `fbr report` refuses such a record first.

| Field | Meaning |
| --- | --- |
| `id`, `cask`, `assetPrefix`, `tagPrefix` | Identity. The three names above are the same string; the release tag is `<tagPrefix><version>`. |
| `appName`, `displayName`, `comment` | Release title and desktop entry `Name=`/`Comment=`. |
| `desktopId` | Launcher name, for an app whose generic name is already taken on a user's desktop — a tool whose name belongs to another program would otherwise ship an entry in its own generic name beside that program's. Names the entry at the AppDir root, its copy under `share/applications`, the entry the cask installs, and the icon. The root name is what a user ends up with: Homebrew's `app_image` artifact installs every root `*.desktop` it finds, so a root entry named after the cask token would land beside the cask's own and give the app two launchers; the pack stage fails on the disagreement. A renamed launcher also makes the cask remove the pre-rename entry (`remove ".local/share/applications/<cask>.desktop"`), which earlier casks wrote and an image packed before the rename still installs. The icon file inside the AppImage keeps the cask token, because the cask copies that name out of the published asset. Absent means the cask token; no app in the tap sets it today. |
| `sourceRepo`, `sourceOwner` | Upstream repo to build from, and the owner of the fallback fork. |
| `sourceDir`, `buildCommand` | Where CI `cd`s before building. `sourceDir` must be `packaging/apps/<app>`: the app id, directory, cask token and asset prefix are one name end to end. |
| `debloatArgs` | pkgforge debloat flags. |
| `buildPackages` | Arch packages CI installs into the build container for this app, beyond the shared toolchain — for libraries that must exist at pack time, e.g. one named in `quickSharun.libraries`. |
| `architectures` | Arches this app ships; the pipeline builds, publishes and checks only these. |
| `binaryTargets` | Names the cask must expose on `PATH` (checked by `fbr cask --action check`). |
| `artifact` | Where the **requested version's** payload comes from: `github-release`, `json-asset`, `mozilla-release`, `update-manifest` or `avakot`; a font app takes `github-release` only. `mozilla-release` requires a `tarball-tree` payload; `update-manifest` and `avakot` require `deb-tree`/`deb-files`; a `github-release` asset template must end in `.deb` (deb payload), `.AppImage` (appimage-tree), `.tar.gz`/`.tar.xz`/`.tar.zst` (tarball-tree) or `.zip` (`font-files`). The old `advisory` alias is removed. |
| `payload` | How the upstream package reaches the cask. `deb-tree`/`deb-files` from a dpkg tree and `appimage-tree` entries go into `AppDir/bin`. `deb-files` also takes `trees`: `{source, target}` directories staged at an AppDir path of their own — outside `bin/` and the paths the pack stages own (`shared/`, `sharun`, `dash`, `AppRun*`, `.env`) — for an app that resolves its data elsewhere (a Tauri payload reads `../lib/<product name>` beside its launcher). `tarball-tree` stages a tarball tree either at the AppDir root (`target: "root"`, the default) so a bundle's own `bin/`, `libexec/`, `lib/` and `share/` keep the relative paths its binaries resolve (`$ORIGIN/../lib`, the CLI's `../libexec/zed-editor`), or into `AppDir/bin` (`target: "bin"`) for a flat application tarball. `root` names the directory inside the tarball; when absent, the tarball must contain exactly one top-level directory. `exclude` skips top-level names/globs while staging, e.g. a desktop entry a bundle ships whose `Exec=` the pipeline renders itself. `font-files` is the font app's payload: the archive entries the cask installs, one `font` stanza each, as basenames with a font extension. Nothing is staged into an AppDir, because a font app has none. |
| `icon` | Icon path plus its hicolor directory: a `WxH` size for a raster icon, or `scalable` for an SVG. `base: "payload"` (default) resolves the path inside the extracted payload; `base: "app"` resolves a repo-owned icon under the app directory, for a payload that ships none; no app in the tap needs it today. The staged icon keeps the source file's extension. |
| `desktopTemplate` | Desktop entry template, relative to the app dir. |
| `caskDesktopEntry` | Optional `{from, exec}`: instead of writing a generated entry, the cask rewrites the `Exec=` line of the desktop entry the payload ships and installs that file (Zed's `share/applications/dev.zed.Zed.desktop`), so `Name=`, `Comment=` and `Icon=` come from upstream. `from` is payload-relative; `exec` must be one `Exec=<command>` line. |
| `updater` | Updater neutralization: JSON key removal, endpoint patch, feed removal, `.env`, runtime hook, residual scan. |
| `quickSharun` | quick-sharun knobs: `hooks` (`ADD_HOOKS`), `env`, `libraries` — absolute paths of libraries the app only `dlopen`s at runtime, passed to quick-sharun as deploy targets (an `ldd` scan never surfaces those, so nothing else would bundle them) — and `targets`, AppDir-relative executables the payload spawns by their own path but does not stage in `bin/` (a bundled runtime such as the Node a payload spawns). quick-sharun deploys a target into `shared/bin`, and the pack stage re-points the declared path at its `bin/<name>` wrapper, the one slot sharun resolves without the environment: the app runs the bundled-loader copy instead of the host-linked original, and the image carries it once. Two targets may not share a basename, which is the wrapper name. |
| `hostHelpers` | Optional AppDir paths under `bin/` the app executes outside the mount. Stashed before quick-sharun and restored after, so they stay host-runnable instead of becoming sharun wrappers. |
| `extraFiles` | Optional `{source, target}` pairs copied verbatim from the app directory into the AppDir after quick-sharun, e.g. Firefox's default prefs under `bin/defaults/pref/`. `target` is AppDir-relative and unique; an existing target whose bytes differ fails the build instead of overwriting the payload. |
| `appDirLinks` | Optional `{link, target}` pairs creating relative symlinks in the finished AppDir before packing, for an app that resolves its own files beside the launcher at the extracted AppImage root: a self-extracting launcher that asks for `resources/bin/<launcher>` there needs the staged tree linked into that shape, e.g. `resources -> bin/resources`. Both paths are AppDir-relative, link paths are unique, and a missing target or an existing link path fails the build. No app in the tap sets it today. |
| `smoke` | Optional post-build smoke-gate exceptions. `ignoreDefunct` names the `/proc/<pid>/comm` values a defunct descendant may carry without failing the gate (an app whose own watcher leaves a `sh` zombie, say); a known upstream leak only, never a stuck launcher. Loader errors and every other defunct child still fail. No app in the tap sets it today. |
| `waylandOnly` | Boolean, `true` by default: the finished AppImage refuses to start without a Wayland session, and refuses one whose socket is not there (a name resolves against `XDG_RUNTIME_DIR`, a path stands as it is, `WAYLAND_SOCKET` needs no path) — the case a toolkit otherwise answers by drawing on Xwayland. The guard is one repo-owned hook (`internal/build/assets/wayland-only.hook`, embedded in the Go binary and installed by `fbr finalize` as `bin/00-wayland-only.hook`), so it is a field rather than a per-app file. An app whose runtime pins itself to X11, which cannot be talked out of it from outside the process, sets it to `false`; no app in the tap does today. |
| `waylandBackend` | Optional, one of `auto`, `gdk`, `electron` or `moz`: the toolkit switch `fbr finalize` appends to that guard, so the window is the toolkit's native Wayland one whatever the host environment says. `gdk` exports `GDK_BACKEND=wayland` (GTK and WebKit payloads); `moz` exports `MOZ_ENABLE_WAYLAND=1` and `GDK_BACKEND=wayland`, because Firefox with the first alone logs "fallback to X11" and starts on Xwayland when the compositor is unreachable, while the second makes GTK refuse the X11 backend; `electron` exports `XDG_SESSION_TYPE=wayland` and `ELECTRON_OZONE_PLATFORM_HINT=wayland`, because Electron 38 made `--ozone-platform=auto` the default and removed the hint variable while 20-37 only read the hint. With `WAYLAND_DISPLAY` set, a 41 build opens a Wayland connection whatever the session type says, so the first line states the session rather than deciding the backend — but a build container exports neither. `auto` exports nothing, for a toolkit that already follows `WAYLAND_DISPLAY` (GPUI's Zed and GitComet, winit's ArtCraft); `check-tools` warns when a descriptor that has not opted out declares neither, so a new app states its answer instead of inheriting silence. |
| `watch` | Optional release-watch block (`feedUrl`, `format`, `versionPattern`, optional `skipPattern`, `repo`, and `versionField` for `"json"`). `format` — `"atom"`, `"json"` or `"github-release"` — must be declared: the API's reader still defaults an absent one to atom, but this validator does not, so a forgotten format fails here instead of silently watching the wrong reader. The pattern matches the feed entry *title* and capture group 1 is the version: the atom entry title, the release `name` for `"github-release"` (falling back to `tag_name` when GitHub left the name empty), or the `versionField` value (a dotted path, e.g. `version`) for `"json"`, which reads a single version string from a JSON document for upstreams like avakot that publish no feed. A `"github-release"` feed must be the pinned `https://api.github.com/repos/<owner>/<repo>/releases/latest` URL, and so must a `"json"` watch that reads a field of the release object behind it; that reader may name only `tag_name` or `name`. Where the source is a choice, the order is the provider's own release or update API first, the git host's Atom feed second and any other feed last: the provider's API answers the version its own updater would install, and a GitHub-hosted app's releases are also published at `https://github.com/<owner>/<repo>/releases.atom`, which needs no token. An Atom title is a human string, so its pattern includes whatever the title puts around the tag (`ArtCraft Launcher v…`, `GitComet v…`) and rejects the prereleases, nightlies and staging tags the feed lists; the reader scans newest-first and takes the first entry the pattern accepts, so a rejected title falls through to the next one. The pinned `"github-release"` and `"json"`/`tag_name` spellings remain where the API's single latest release is the better source, such as a watch that must read the machine-set tag: they go through the API with its token and rate limit, and because the latest-release endpoint answers only a release that is neither a draft nor a prerelease, a `skipPattern` for those titles has nothing left to drop there. A retitled release can move a title-based watch away from the tag artifact resolution matches, so the descriptor is where that is corrected. The API reads this block for the version it dispatches; the tap never fetches it, so there is no feed-versus-artifact comparison. The order is applied when a descriptor is written, not at watch time, because one source is declared and the reader takes that single `feedUrl` rather than trying the next one. |

### Artifact kinds

The artifact is **declared**, never searched at runtime. The requested version
is the only version input: no resolver selects "the newest". The preference
order for choosing a declared artifact (`.deb` → tarball → `.AppImage`) applies
when a descriptor is written, not to a build: a `.deb` for the architecture
wins over a tarball, which wins over an upstream `.AppImage`. A `.rpm` is never
a candidate, because this pipeline cannot unpack one.

| Kind | Version and payload source |
| --- | --- |
| `github-release` | The release whose tag normalizes to the requested version, and the declared asset for the architecture. A `tagPrefix` plus `assetNameTemplate`; the template substitutes `{version}`, `{arch}` (amd64) and `{appimage_arch}` (x86_64), and must carry a placeholder. The asset's `digest` and `size` are required; a missing tag, asset or digest is not-ready. A `.AppImage` asset additionally cross-checks the release's electron-builder update yml (SHA-512 + size); every other container is verified by the release's published SHA-256. |
| `json-asset` | A pinned https update document (VS Code's `linux-x64` endpoint) naming the asset URL, SHA-256 and version at `urlField`, `sha256Field` and `versionField`. The document's version must equal the requested version; a missing digest is not-ready. The payload is downloaded, verified and measured. |
| `mozilla-release` | The release tarball at `urlTemplate` plus its detached `.asc` signature at `signatureTemplate` (e.g. `{url}.asc`). The signature is verified with `gpgv` against the pinned release key (`keyPath`, `fingerprint`) before SHA-256 and size are computed from the verified bytes. A missing tarball or signature, or a failed signature, is not-ready. No `.deb`, no package repository. |
| `update-manifest` | A pinned https JSON manifest publishing the version and per-asset SHA-256/size. The manifest's version must equal the requested version; the `assetTemplate` entry (`{arch}` substituted) must carry that version as a download-path segment on a pinned host. A mismatch, a missing entry or a missing digest is not-ready. |
| `avakot` (in `custom/`) | Provider-specific manifest: avakot's `manifest.json` serves an `artifacts` map with a fixed entry name, static download URLs and no published size. The manifest and per-entry versions must equal the requested version; the payload is measured from the verified download (downloaded and discarded in `--metadata-only` mode). A missing entry or digest is not-ready. |

## `fbr` CLI

```
fbr list-apps [--json] [--kind appimage|font]
                                             app ids; --kind filters to the
                                             apps with (or without) a build
fbr resolve-app --name X                     app name -> app id
fbr descriptor --app X [--field a.b]         validated descriptor (or one field)
fbr descriptor-schema                        JSON Schema for app.json (editor validation)
fbr descriptor-env --app X [--format env|output]
                                             KEY=VALUE lines for $GITHUB_ENV/$GITHUB_OUTPUT
fbr build --app X [--repo D] [--failure-out F]
                                             run the Go AppImage build pipeline
fbr check --all [--repo D]                   validate every descriptor, CI projection,
                                             schema export and cask
fbr check-desktop-entries --app X [--applications-dir D] [--repo D]
                                             require exactly one installed desktop entry for the app
fbr pin-builder-image --pins-file F --image-ref R
                                             rewrite the pinned builder image ref in pins.json
fbr verify-builder-image --pinned-ref R --sha-ref S --commit C --source-url U
                                             verify a pushed builder image's labels and sha tag
fbr ci plan-apps --requested X|all [--repo D]
                                             GITHUB_OUTPUT lines for the build app list
fbr ci matrix --app X [--repo D]             pinned builder image + build matrix
fbr ci source --source-repo R --source-owner O
                                             choose the upstream repo (repo=...)
fbr ci detect --app X [--tap D] [--source-dir D]
     [--requested-version V] [--force-build] [--repository R]
                                             resolve and gate across architectures
fbr ci report --requested-app X --run-id N --run-attempt A
     --output F [--public-output F] [--app X] [--fragments-dir D]
     [--download-outcome O] [--detect-failure-code C]
     [--detect-result S] [--build-result S] [--publish-result S]
     [--pin-cask-result S] [--skipped] [--repair-cask] [--not-ready]
     [--reason R] [--resolved-version V] [--cask-version V]
     [--request-id ID]                       merge fragments into the run record
fbr ci publish-rollback --tag T [--release-created]
     [--release-exists] [--tag-exists]       print the rollback action; message on stderr
fbr resolve --app X --arch A --requested-version V
     --output-dir D --metadata F
     [--metadata-only] [--failure-out F]     resolve the requested version; a missing
                                             artifact exits 8 (not-ready), a classified
                                             failure writes its verdict to F
fbr metadata --file F --field version|sha256|url|path
fbr gate --app X --requested-version V [--artifact-version V]
     [--release-exists] [--tap T]            cask gate decision; omit --artifact-version
                                             when resolve was not-ready, and the gate
                                             reports the typed not-ready skip
fbr report --app X --phase P --stage S --message M --run-id N
     --run-attempt A --output F [--code C] [--reason not-ready]
     [--event-id UUID] [--request-id ID] [--public-output F]
     [--resolved-version V] [--cask-version V]
     [--evidence k=v]...                     write the machine-readable run record the API
                                             reads; --phase is accepted|succeeded|failed|
                                             skipped, --event-id defaults to a fresh UUID,
                                             and --public-output is the artifact copy with
                                             request_id redacted
fbr retry-plan --reports-dir D --attempt N
     --conclusion S                          decide from a completed run's failed records
                                             whether the CI re-runs it; prints the plan
                                             JSON the retry workflow executes
fbr cask --action read|set-version|check     read, re-pin or check casks
     [--app X] [--tap T] [--version V]       set-version takes --version plus the
     [--sha256-x86-64 H] [--sha256-arm-64 H] checksum of each architecture the
     [--sha256 H]                            descriptor ships; an arch-independent
                                             font cask pins one --sha256 instead
fbr release-prune --prefix P --keep N TAGS   stale release versions to prune, oldest first
fbr release-cleanup --prefix P [--prefix P]... TAGS
                                             releases outside every current tag prefix
fbr release-notes --app X --asset-dir D      release-notes markdown
     [--upstream arch=SHA=URL]... [--output F]
fbr neutralize --app X --appdir D [--failure-out F]
                                             disable the in-AppDir updater; a surviving
                                             endpoint is classified as UPDATER_RESIDUAL
fbr finalize --app X --appdir D              write .env and install the hook
fbr render-desktop --app X --version V --appdir D
fbr arch --arch S                            arch spelling -> "<deb-arch> <appimage-arch>"
fbr version-compare A B                      dpkg-equivalent comparison (-1|0|1)
fbr version-compare --sort A B [C ...]       dpkg-order a list ascending, one per line
```

Every command declares its flags: an unknown or duplicate flag is a usage error
(exit 2), never silently ignored. A typed not-ready verdict exits 8 and writes
no failure fragment. A classified failure exits 3 (upstream unavailable), 4
(guard violation), 5 (checksum mismatch), 6 (updater residual) or 7 (upstream
conflict) and, when the caller passed `--failure-out`, leaves the run-record
fragment there. Every other failure exits 1, which the record reports
UNCLASSIFIED. `fbr ci` is the workflow-facing layer: its commands print
`GITHUB_OUTPUT` lines except `publish-rollback`, which prints the action
token on stdout and its human message on stderr.

## The run record

Each build answers with one JSON record per app and phase. The workflow POSTs
the full record, OIDC-authenticated, to the API's `/v1/homebrew/tap/event`
endpoint (written by `fbr report`); the concluding `succeeded`/`failed`/
`skipped` record is also uploaded as a public `run-report-<app>` artifact, the
input `retry.yml` reads. The phases are the API's contract: `accepted` goes out
from the plan job before planning can fail (this is how the API binds the
attempt to the run), and `succeeded`/`failed`/`skipped` conclude it from the
report job. A cask-only repair reports `succeeded`: the API treats the observed
cask pin as the truth. The record also carries `run_attempt`, `stage`, `class`,
`retryable` and `retry_after_seconds` for the CI's own retry decision; the API
ignores them. There is no `schema` field.

`request_id` is the API's correlation id for the dispatch that caused the run
(null for manual runs); it stays in the POSTed record, is redacted to null in
the artifact, and is never traced into logs. `event_id` is a UUID, fresh per
report and stable across delivery retries: delivery lives in
`.github/actions/deliver-report`, which fetches a fresh GitHub OIDC token
(audience `api.edgarcnp.dev`) for every attempt — a token may deliver one body
— and retries 429/5xx with the same body while 401, 413, 415 and 422 are
permanent. The API accepts tokens only from `refs/heads/main`,
`workflow_dispatch` runs of `dispatch.yml`, `build.yml` or `build-appimage.yml`.

A manual run has no request id, so it uploads its artifact but stays out of the
API's inbox. A manual run with no requested version resolves the cask pin. A
dispatched run resolves the version the API asked for; when the vendor has not
published that artifact yet, resolve returns a typed not-ready and the gate
reports a `skipped` record with `reason: "not-ready"` (the human `message` also
names it), and the API asks again later. A not-ready is **never** `failed`, and
the tap never builds an older version instead. The tap does not re-run skips:
`retry.yml` consumes the public copy and `fbr retry-plan` decides only on failed
records, from the record's own verdict:

- `phase`/`stage`/`code` — what happened, where, and why. `code` carries its
  own verdict (`class`, `retryable`, `retry_after_seconds`), so the retry plan
  needs no table from this repository. A `skipped` record may carry the typed
  `reason: not-ready`; the API reads that field to wait and ask again, never the
  human message.
- `evidence` — what the transport said, e.g. `http_status`,
  `retry_after_seconds`, `reason`, `rate_limited` on a transient failure. A
  value is one line of at most 256 bytes, and the serialized map at most 4096
  bytes; the API rejects a record beyond either bound, so `fbr report` and the
  failure-fragment writer refuse it first. The message is clamped at 2 KiB with
  a truncation marker, so an over-long one never costs the record; the whole
  body is capped at 64 KiB.
- `resolved_version` / `cask_version` — the resolved (requested) version and
  the cask pin.

A failure site writes a fragment (`{"code","message","stage"?,"evidence"?}`)
before exiting; the report job downloads the fragments and prefers the site's
verdict over its job-level fallback, logging the download's real outcome and
what landed on disk so a fragment that goes missing cannot change a verdict
without a trace. An absent record means the run died before
the report job could start (runner loss, cancellation), which is
infrastructure, not a verdict — and the one failure `retry.yml` re-runs without
a classification. The retry budget is `MaxAttempts` in `internal/retry/retry.go`
(initial run plus one re-run), and a record's `retry_after_seconds` paces the
next attempt, capped.

## Verification model

Each check lives in one place:

- **Hosts** — every download validates the final URL's protocol and host
  against a pinned allow-list (intermediate redirect hops are not inspected; the
  runtime follows the chain). GitHub asset hosts come from one shared list, so
  an artifact resolver cannot forget an edge host.
- **Content** — size caps, a SHA-256 for every payload, a SHA-512 cross-check
  for the AppImage update yml, and a detached-signature verification for the
  Mozilla release tarball, with constant-time digest comparison and atomic
  writes. A payload with no digest is not-ready, never downloaded on trust.
- **Paths** — metadata and key paths stay inside their output directory (or, for
  keys, inside the repo); descriptor paths are repo-relative.
- **Updaters** — descriptor-declared, then verified: a survivor declared
  `severity: error` fails the build, while a `warning` scan records it instead
  (opencode-desktop and wfhelper intentionally leave inert copies behind).
- **Casks** — one parser reads `Casks/*.rb`; `fbr cask --action check` asserts
  the cask agrees with its descriptor (URL, asset name, binaries, icon size,
  desktop entry — written from the template, or patched from the payload when
  `caskDesktopEntry` is set — the pre-rename entry's removal when `desktopId`
  renames the launcher, and zap paths).
- **The build** — the smoke gate runs the AppImage headless and fails on
  dynamic-loader errors and on a launcher left waiting on a defunct child (a
  child still unreaped after `SMOKE_DEFUNCT_SECONDS`, default 3, means the app
  never got past it — the way a host-glibc mismatch reaches the gate, because
  the dead child's stderr goes nowhere). It is a Wayland display for a
  Wayland-only app, not Xvfb: the gate starts
  `weston --no-config --backend=headless-backend.so` in a private
  `XDG_RUNTIME_DIR`, hands the app that socket by absolute path, and stops the
  compositor after the window. An app that opted out (`waylandOnly: false`) is
  given an Xvfb display instead, so the gate keeps starting it rather than
  watching it refuse a compositor it never asked for. A descriptor's
  `smoke.ignoreDefunct` skips a known upstream leak by process name; every
  other defunct child still fails. It passes `--no-sandbox` only to an app that
  declares `waylandBackend: "electron"` — the descriptor's own statement that
  the toolkit is Chromium, whichever way its payload was staged — because a
  native bundle rejects the flag and exits before it starts, which would make
  the gate vacuous. The release pins the AppImage SHA-256 back into the cask.
- **The installed launcher** — `cask-smoke.yml` installs every cask and runs
  `fbr check-desktop-entries`, which requires exactly one
  entry in the applications directory for that app: the artifact's entry and
  the cask's postflight entry must be the same file. The build gate asserts
  the root name; this one asserts what a user's desktop actually received.

## Adding an app

1. `apps/<app>/app.json` — copy a similar descriptor and adjust the artifact,
   payload, icon and updater sections.
2. `apps/<app>/templates/<name>.desktop`, plus a `build.sh` shim that execs
   `${FBR_BIN:-<tap>/packaging/bin/fbr} build --app <app>` (copy an existing
   one).
3. `Casks/<app>.rb` with `version "0.0.0"` and zero placeholder checksums; the
   first publish fills both. Never start the cask at the upstream head: the
   watcher dispatches only when the feed is newer than the pinned version, so
   a cask already at the feed version reads as up-to-date and its first build
   never runs. A manual first build must name the version explicitly
   (`requested_version` / `PACKAGE_VERSION`), because `0.0.0` has no artifact
   and resolve answers not-ready.
4. The cask's `zap trash:` lists every per-user path the app writes: its XDG
   config, data, cache and state directories, the desktop entry and icon the
   postflight writes, and any autostart entry the app creates. It never lists
   a path a bundled helper shares with a standalone install (for example
   `~/.opencode`, `~/.config/opencode` or `~/.pi`) or another app's profile;
   those shared paths belong in the app README and the cask caveat.

Nothing else — the build matrix and the dispatch route read the descriptor
directory.

Adding a font needs two: `fonts/<app>/app.json` (**not** `apps/`) and
`Casks/<app>.rb` with a real version and checksum, because nothing publishes it
here. The next section has both shapes.

## Font apps

A `"kind": "font"` descriptor under `fonts/<app>/app.json` packages a font
family the way Homebrew's own `font-*` casks do: the cask points at an upstream
release archive and names the entries it installs. There is no payload to stage,
no AppDir, no AppImage and no build, so `list-apps --kind appimage` is what the
build matrix and the dispatch plan read, and `fbr descriptor-env`, `resolve`,
`gate`, `neutralize`, `render-desktop` and `build` refuse a font app
by name rather than running against fields it does not carry. The API's
discovery reads `packaging/apps/` only, so a font is not an app it can dispatch
either — which is the point: there is nothing here to build.

```json
{
  "kind": "font",
  "id": "font-maple-mono-normal-nl-nf-mono",
  "cask": "font-maple-mono-normal-nl-nf-mono",
  "appName": "Maple Mono Normal NL NFMono",
  "homepage": "https://font.subf.dev/en/",
  "channel": "prerelease",
  "artifact": {
    "kind": "github-release",
    "repository": "https://api.github.com/repos/subframe7536/maple-font",
    "assetNameTemplate": "MapleMonoNormalNL-NFMono-unhinted.zip",
    "tagPrefix": "v",
    "packageName": "maple-mono"
  },
  "payload": { "kind": "font-files", "files": ["MapleMonoNormalNL-NFM-Regular.ttf"] }
}
```

What differs from an AppImage app:

- **It lives in `fonts/`, not `apps/`.** The directory is the kind, and a
  descriptor whose `kind` disagrees with it fails validation.
- **The token carries Homebrew's `font-` prefix**, because that is what a font
cask is named upstream and a future official cask then supersedes this one by
token rather than beside it. The id, the cask, the directory and the descriptor
`cask` are still one string.
- **A fixed asset name is expected.** Font archives are usually not
version-stamped, so the template may carry no placeholder; the release tag in
the URL is the pin. An `{arch}` or `{appimage_arch}` token is refused, because
the same file serves every architecture.
- **The cask pins one `sha256` and no `depends_on arch`.** `checkCask` asserts
that, and refuses `app_image`, `binary` and `postflight_steps` on a font cask.
- **`channel` is the reminder.** `"prerelease"` renders a cask that explains the
pin in `caveats` and skips `livecheck`, so nothing proposes the older stable
release; `"stable"` refuses both and requires a livecheck block. Flipping the
field without the cask fails `fbr cask --action check`, and so does the reverse.

### Pinning and re-pinning

A font cask is re-pinned by hand: no release is published here, so nothing else
writes its version. Take the digest from the release rather than typing it —
`fbr resolve --metadata-only` fetches the release's own SHA-256 and size for the
requested version — then hand it to `set-version`:

```sh
packaging/scripts/setup-fbr.sh .
packaging/bin/fbr resolve --app <app> \
  --requested-version 8.0-beta.4 --output-dir /tmp/font --metadata /tmp/font/m.json \
  --metadata-only
packaging/bin/fbr metadata --file /tmp/font/m.json --field sha256
packaging/bin/fbr cask --action set-version --app <app> \
  --version 8.0-beta.4 --sha256 <digest>
```

`resolve` refuses `--arch` for a font app: the archive is the same file on every
architecture, so there is nothing to choose, and `fbr resolve` selects the
release marked prerelease only because the descriptor's `channel` says so. Nor
does it download the archive: `--metadata-only` reads the release's published
SHA-256 and size, which is exactly what the cask pin needs.

When the pinned family reaches stable, do the same with the stable version and
flip `channel` to `"stable"`: the caveats and the `livecheck` skip come out of
the cask in the same change. If Homebrew ships the variant itself by then, drop
the cask and point at theirs instead.

## Build model

Builds run in the pinned base builder image (`packaging/builder/Dockerfile`):
`ghcr.io/edgarcnp/fbr-builder-base`, one Arch environment carrying the shared
toolchain, including the Go toolchain that builds `fbr`. Pack-time libraries an app needs beyond it are declared in the
descriptor's `buildPackages` and installed by the build job. The builder
workflow tags one manifest with a sortable version (`YYYY.MM.DD.<run>`) and
`sha-<short>`, and labels it with the OCI source, revision and version. It
disables BuildKit's provenance and SBOM attestations, which would otherwise
attach to an image index as untagged child manifests and show up as untagged
versions in the registry. Its `pin` job reads those labels back from GHCR —
refusing the image unless they name this commit and tag, and the sha tag
resolves to the same digest — before committing the version tag+digest into
`packaging/builder/pins.json`, which the build job reads for its container, so
the reference cannot drift from the image. The workflow also prunes the
registry after each main run, keeping the newest three images, so a build
re-run whose pin has fallen outside that window can no longer pull its
container. The build job then upgrades the
container (`pacman -Syu`) before installing anything: the image's package
database is frozen at build time while mirrors keep only the current package
files, so dependency resolution follows the live repos between image rebuilds.
`linuxdeploy` was retired:
`quick-sharun` bundles the app's dynamic-linker closure **including glibc and
ld-linux**, so the AppImages have no host-libc dependency and run on musl,
non-FHS and old distros.

- The descriptor's `quickSharun` block is exported before `quick-sharun` runs,
  so a local `build.sh` behaves like CI. Every app deploys pkgforge's
  `fix-namespaces.hook` (offers to lift the unprivileged-userns restriction some
  distros impose). `OPTIMIZE_LAUNCH` stays off: appimagetool's DWARFS profiling
  pass relaunches the AppImage through `/dev/fuse`, which the build container
  does not have, and the pass fails the build outright rather than skipping.
- `quick-sharun` hardlinks `sharun` over every nested `bin/` executable whose
  basename also lands in `shared/bin`, and over `lib/` executables deployed
  via `ADD_DIR` (the webkit2gtk helpers in `lib/webkit2gtk-4.1`). Only a
  wrapper directly under `bin/` resolves at runtime, so the pack stage
  re-points nested and `lib/` wrappers at the working `bin/<name>` wrapper,
  then fails the build on any sharun hardlink outside the legal slots.
- Helpers the app executes outside the mount take a different path: the
  descriptor's `hostHelpers` lists `bin/`-relative files that are stashed before
  `quick-sharun` and restored after, with auto-created `bin/<name>` wrappers
  and their `shared/bin/<name>` duplicates removed. A sharun wrapper cannot run
  outside the mount (it resolves `shared/bin` from its own location), so
  without this an app that copies a helper out at runtime (e.g. a Tauri
  payload's sidecar CLI) ships a helper that dies with `Interpreter not found!`.
  No app in the tap sets it today.
- A staged payload tree can keep its libraries beside its binaries (Firefox's
  release tree does, and those libraries carry no `$ORIGIN` rpath). The
  pack stage runs `quick-sharun` with `LD_LIBRARY_PATH=<AppDir>/bin` for exactly
  that call, so the closure scan resolves the siblings instead of aborting on
  "missing libraries".
- A bundle tarball (Zed) keeps its own layout at the AppDir root — `bin/zed`
  (the CLI), `libexec/zed-editor` (the editor), `lib/`, `share/` — because both
  binaries resolve `$ORIGIN/../lib` and the CLI spawns `../libexec/zed-editor`.
  `quick-sharun` still deploys the editor as a target, so its dlopen surface
  (Vulkan, GL) is bundled: the editor lands in `shared/bin/zed-editor` with a
  `bin/zed-editor` wrapper beside it. That wrapper is the one the CLI has to
  reach: the CLI execs its sibling itself, and a direct exec runs the host's
  `ld-linux` while the rpath pulls the bundled libc, so on a host older than the
  bundled glibc the editor dies on a `GLIBC_PRIVATE` symbol before it can open a
  window while the CLI waits on it forever — the report is "the processes are
  there and no window appears" (Zed 1.27.0 on host glibc 2.43 against bundled
  2.44: `__pointer_chk_guard`). The pack stage replaces every
  `libexec/<name>` whose `bin/<name>` wrapper `quick-sharun` created with a shim
  that re-exports `APPDIR`/`SHARUN_DIR` and execs that wrapper, so the editor and
  its crash-handler re-exec always start under the bundled loader; `zed
  --version` still reports `<AppDir>/libexec/zed-editor`. Zed links `libasound`,
  which the builder image does not carry, so its descriptor installs it through
  `buildPackages: ["alsa-lib"]`.
- Three things stay in this pipeline rather than delegating to `quick-sharun`:
  updater neutralization, the smoke gate (run against the packed AppImage), and
  the `appimagetool` invocation (so no zsync updater feed is embedded).
- Pack-time-only libraries come from `buildPackages`: little-genius installs
  the webkit2gtk/GTK closure (+ X11 libs, mirroring upstream
  `webkit2gtk4-demo-appimage.sh`) plus `libayatana-appindicator`, then debloats
  with `--add-common --prefer-nano webkit2gtk-4.1-mini gdk-pixbuf2-mini`.
- Apps whose AppImage bundles the GTK stack (Electron, Firefox and WebKitGTK)
  request the debloated `gdk-pixbuf2-mini` alongside `--add-common`: the
  debloated `glycin-mini` asset is glycin-ng, which lags Arch's `gdk-pixbuf2`
  (the 2.44.8 build calls glycin 2.2 API that glycin-ng lacks, and the packed
  AppImage then fails the smoke gate with `undefined symbol:
  gly_pixel_density_new`). The mini gdk-pixbuf is built without glycin and
  decodes through its built-in loaders.

`scripts/install-anylinux-tools.sh` fetches `quick-sharun` and
`get-debloated-pkgs` from a URL addressed by a commit digest of
pkgforge-dev/Anylinux-AppImages, so one Renovate pin fixes the exact bytes of
both — including what `quick-sharun` downloads for itself at build time. Only
`appimagetool` is overridden, by the builder image's pinned build.

## Local run

```sh
packaging/scripts/setup-fbr.sh .
TARGET_ARCH=amd64 PACKAGE_VERSION=1.137.0 packaging/apps/vscode/build.sh
```

`setup-fbr.sh` builds `packaging/bin/fbr` with the repository's Go version;
when no matching `go` is on `PATH` it downloads the pinned toolchain through
`packaging/scripts/install-go.sh`. `PACKAGE_VERSION` is the requested version
and is required: the resolver only returns that version's artifact, and the
build fails if the resolved version differs (CI always sets it from the
dispatch or the cask pin). Requires an Arch Linux system — the builder image
(`packaging/builder/Dockerfile`) is the supported one — plus Go 1.27.5 on
`PATH` (or network access for the pinned download), the app's own tooling
(`dpkg-deb`, `gpg`/`gpgv`), `quick-sharun` in `PATH`, `weston` and
`xvfb-run` for the smoke gate (it runs a Wayland-only app on a headless
Wayland compositor and an X11-only one on Xvfb) and `APPIMAGETOOL` pointing
at the uruntime `appimagetool`. The shim runs the Go binary; output lands in
`<tap>/dist/`.

## Dependency pinning

Renovate opens one reviewed PR per dependency (automerge off), with the
grouped rules in `renovate.json` for routine bumps:

| Dependency | Declared in | Manager |
| --- | --- | --- |
| Go toolchain | `packaging/scripts/install-go.sh` (`GO_VERSION`; checksums beside it) | regex custom manager (`golang-version`) |
| GitHub Actions | workflow `uses:` | github-actions (SHA re-pinned) |
| `Homebrew/actions` | workflow `uses:` (SHA plus CalVer comment) | regex custom manager (the built-in manager truncates the four-part CalVer tag) |
| Container images | workflow `container:`, including the nested matrix image, and the builder Dockerfile's `FROM` | docker (regex for the matrix) |
| Builder image (`fbr-builder-base`) | `packaging/builder/pins.json` | pinned by the builder workflow's `pin` job, not Renovate |
| Runner labels | `runs-on:`, and the labels the build matrix bakes in | github-runners (regex for `packaging/internal/ci/matrix.go`) |
| actionlint, pkgforge `appimagetool` | workflow (actionlint), builder Dockerfile (appimagetool) | regex custom managers |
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
through `fbr cask`.

No tool carries a local SHA-256 for Renovate to trip over except Go, whose
pinned digests live beside `GO_VERSION` in `install-go.sh` and must be
updated in the same PR: `actionlint` and pkgforge `appimagetool` are
downloaded from a URL addressed by the version Renovate bumps, so a version PR
needs no hand-edited pin — both trust whatever GitHub serves over HTTPS
(pkgforge publishes only b3sum sidecars, served from the same release as the
binary, so they would add no trust).

## Production gate

Unit tests do not exercise `quick-sharun`, `appimagetool` or the smoke test.
A main push runs the fast `check-tools.sh` and test gates; the full
**Pipeline smoke (build only)** workflow is manual, because six AppImage builds
are expensive. Run it before releasing a change that touches the descriptor
schema, the staging stages, or the pack/smoke path. It builds one app per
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
action and shell-script contracts (those build `fbr` in `TestMain` and need
`bash`). `gofmt -l .` and
`go vet ./...` are part of the same gate. The push/PR workflow's
`go-engine` job installs the pinned toolchain through `install-go.sh` and
runs all three plus `go build ./cmd/fbr`. The signature tests need
`gpg`/`gpgv` (the `gnupg` package).

`packaging/scripts/check-tools.sh` builds `packaging/bin/fbr` on demand and
runs `fbr check --all`: every descriptor, its CI projection, the JSON Schema
export and every cask, without a build.

`packaging/scripts/style.sh` runs `brew style` over the authored Ruby, shell
and workflow files. `scripts/check-style.sh` runs the full local gate —
shellcheck, the Go gates when `go` is on `PATH`, `check-tools.sh`, brew
style/audit and actionlint — the same set CI runs per PR and main push.
