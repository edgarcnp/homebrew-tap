# Packaging contracts

> Status: the Go engine is the implementation; this file records the external
> contracts the CLI, build pipeline, records and workflows preserve. If this
> ledger and the implementation disagree, the implementation is the current
> behavior and the ledger is corrected; any intentional contract change updates
> this file in the same change.

## 1. CLI surface

Invocation: `tapbuild <command> [flags]`.

- `--help` or `-h` as the first argument prints usage to stdout and exits 0.
- No arguments prints usage to stdout and exits 2.
- An unknown command prints `ERROR: Unknown command: <name>` followed by usage
  to stderr and exits 2.
- Every command declares its options. Unknown options, duplicate
  non-repeatable options, missing values and unexpected positionals are usage
  errors: `ERROR: <message>` on stderr and exit 2. Parser error wording is not
  frozen; exit code 2 and the `ERROR:` line are.
- String options accept `--name value` and `--name=value`; boolean options
  take no value; `--` ends option parsing.
- Required-flag failures are usage errors with
  `Missing required flag --<name>` (an explicitly empty value fails `Str`
  the same way).

| Command | Options | Contract |
| --- | --- | --- |
| `list-apps` | [`--json`] [`--kind appimage\|font`] | Print sorted app ids, one per line, or a JSON array. Reject any other kind. |
| `resolve-app` | `--name` | Print the app id. Unknown name logs `[ERROR] unknown app '<name>' (known: ...)` to stderr and exits 1 without an extra `ERROR:` line. |
| `descriptor` | `--app` [`--field a.b`] [`--failure-out`] | Print the validated descriptor (pretty JSON) or one dotted field (scalar as text, object/array as JSON). Missing field is a usage error. |
| `descriptor-schema` | none | Print the JSON Schema for `app.json` (pretty JSON). |
| `descriptor-env` | `--app` [`--format env\|output`] [`--failure-out`] | AppImage apps only; default `env`. Print the CI projection lines (see fixture): `env` keys `APP_ID APP_NAME APP_CASK ASSET_PREFIX TAG_PREFIX SOURCE_REPO SOURCE_OWNER SOURCE_DIR BUILD_COMMAND DEBLOAT_ARGS BUILD_PACKAGES APP_ARCHITECTURES`; `output` keys `id name cask asset_prefix tag_prefix source_repo source_owner source_dir build_command debloat_args build_packages architectures`. |
| `resolve` | `--app` `--arch` `--requested-version` `--output-dir` `--metadata` [`--metadata-only`] [`--failure-out`] | Resolve only the requested version. Font apps refuse `--arch`; AppImage apps require it (`amd64`/`arm64`). Print the downloaded payload path, or the metadata path with `--metadata-only`. Missing artifact is typed not-ready: exit 8, no fragment. Classified failures exit 3–7 and write a fragment when `--failure-out` is given. |
| `metadata` | `--file` `--field` | Read a metadata document and print one field. `version sha256 url path` plus raw keys are accepted; `url` is `repository + "/" + repositoryPath`, `path` is `metadata.path ?? metadataPath`; unknown field fails exit 1. |
| `gate` | `--app` `--requested-version` [`--artifact-version`] [`--release-exists`] [`--force`] [`--tap`] | Print `GITHUB_OUTPUT` lines: `cask_version=`, `action=build\|skip\|repair-cask`, `reason=`, `not_ready=true\|false`, `skipped=true\|false`, `repair_cask=true\|false`. Omit `--artifact-version` when resolve was not-ready. AppImage apps only. |
| `report` | `--app` `--phase` `--stage` `--message` `--run-id` `--run-attempt` `--output` [`--code`] [`--reason`] [`--event-id`] [`--request-id`] [`--public-output`] [`--resolved-version`] [`--cask-version`] [`--evidence k=v`]... | Validate inputs (phases, stages, codes, reasons, positive integer ids, evidence keys/values, public path different from output) and atomically write the run record to `--output`; print that path. With `--public-output` also write the redacted public copy. See §3. |
| `retry-plan` | `--reports-dir` `--attempt` `--conclusion failure\|timed_out` | Read the public run-report files from the directory and print the retry plan JSON. Positive integer attempt; `MAX_ATTEMPTS = 2` initial+rerun, delay cap 300 s. |
| `release-prune` | `--prefix` `--keep` tags... | Print stale release versions (dpkg order, oldest first) for tags under `--prefix`; keep newest N; info line on stderr. |
| `release-cleanup` | `--prefix` (repeatable) tags... | Print tags whose version/prefix is outside every current tag prefix; info line on stderr. |
| `release-notes` | `--app` `--asset-dir` [`--upstream arch=SHA=URL`]... [`--output`] | Print release-notes Markdown or write it to `--output`. `--upstream` spec is `amd64\|arm64=<64 hex>=<https URL>`; duplicate arch is a usage error. |
| `cask` | [`--action read\|check\|set-version`] [`--app`] [`--tap`] [`--version`] [`--sha256`] [`--sha256-x86-64`] [`--sha256-arm-64`] | Default action `read`, default tap is the discovered repository root (`--tap` overrides). `read` prints cask JSON state; `check` without `--app` checks all apps and fails on any problem; `set-version` updates version/checksums per descriptor arches (font: `--sha256` only; appimage: arch flags per shipped arch) and prints the cask path. |
| `neutralize` | `--app` `--appdir` [`--failure-out`] | Disable the app's updater in the AppDir and run the residual scan; log `[INFO]`/`[WARN]` lines; surviving endpoint is `UPDATER_RESIDUAL` exit 6. AppImage apps only. |
| `finalize` | `--app` `--appdir` | Write updater `.env`, the app's runtime hook, and the Wayland-only hook (`bin/00-wayland-only.hook` with backend lines); log `[INFO]` notes. AppImage apps only. |
| `render-desktop` | `--app` `--version` `--appdir` | Render the desktop entry to `<appdir>/<launcherId>.desktop` and print that path. AppImage apps only. |
| `arch` | `--arch` | Map `amd64\|x86_64` to `amd64` and `arm64\|aarch64` to `arm64`; print `<deb-arch> <appimage-arch>` (e.g. `amd64 x86_64`, `arm64 aarch64`). |
| `version-compare` | [`--sort`] versions... | Without `--sort` compare exactly two Debian versions and print `-1`, `0` or `1`; with `--sort` print all arguments in ascending dpkg order, one per line. |
| `build` | `--app` [`--repo`] [`--failure-out`] | Run the Go build pipeline for one AppImage app: resolve, extract, stage, neutralize, render desktop, install icon, pack/finalize/desktop gate/smoke gate. Classified failures write the fragment to `--failure-out` (or `TAPBUILD_FAILURE_OUT` when the flag is absent); typed not-ready exits 8 with no fragment. |
| `ci` | `plan-apps --requested NAME|all`, `matrix --app`, `source --source-repo --source-owner`, `detect --app [--tap] [--source-dir] [--requested-version] [--force-build] [--repository]`, `report --requested-app [--app] --run-id --run-attempt --output ...`, `publish-rollback --tag [--release-created] [--release-exists] [--tag-exists]` | Workflow-facing logic moved out of YAML: plan the build app list, select the pinned builder image and matrix, choose the source repository, resolve/gate across architectures, merge failure fragments into the run record, and decide publish rollback. Outputs `GITHUB_OUTPUT` lines except `report` (prints the written output path on stdout; warnings/landed files on stderr) and `publish-rollback` (prints the action; message on stderr). |
| `check` | `--all` [`--repo`] | Validate every descriptor, exercise the AppImage CI projection, export the JSON Schema and check every cask against its descriptor. Prints `checked <app>`; warnings on stderr; problems exit 1. |
| `check-desktop-entries` | `--app` [`--applications-dir D`] [`--repo D`] | Require exactly one installed desktop entry for the app: the launcher entry (or the payload entry's basename when `caskDesktopEntry` is set), matched by the app's binaries or AppImage. Prints `ok <app>: <entry>`; failures exit 1 with the diagnostic on stderr. |
| `pin-builder-image` | `--pins-file F` `--image-ref R` | Rewrite the single `"image"` ref in `pins.json` after validating the owner (`GITHUB_REPOSITORY_OWNER` or the file's existing owner, lowercased) and the pinned `ghcr.io/<owner>/tapbuild-base:<date>.<run>@sha256:<64 hex>` shape. A failure leaves the file untouched. |
| `verify-builder-image` | `--pinned-ref R` `--sha-ref S` `--commit C` `--source-url U` | Pull and inspect the image with `$DOCKER` (default `docker`): the OCI revision, version and source labels must match, and the `sha-<short>` tag must resolve to the same digest. Info line on stderr. |

### Domain invariants (not just CLI details)

- There is one version in play: the requested version from dispatch, or the cask
  pin for a manual run. Resolvers never select “the newest”.
- Missing artifact/not-ready is a verdict, never a failure: exit 8, no failure
  fragment, workflow reports `skipped` with `reason: "not-ready"`, API asks
  again later. The tap never builds an older version instead.
- The tap never re-runs a `skipped` record; `retry-plan` acts on failures
  only. A failed run with no report is infrastructure and is re-runnable within
  the attempt budget; any terminal (non-retryable) failure holds the whole run.
- The cask version is the pin truth: a repair-cask report is `succeeded`.
- Successful manual runs without `request_id` upload their artifact but stay
  out of the API inbox.

## 2. Exit codes and failure classification

| Exit | Meaning | Fragment on `--failure-out`? |
| --- | --- | --- |
| 0 | success | no |
| 1 | generic failure, or `DESCRIPTOR_INVALID` | only for `DescriptorError` / classified `ci.Failure` |
| 2 | usage error (parse/validation/caller bug) | no, except `ci detect` maps a resolver usage error to a `USAGE` fragment |
| 3 | `UPSTREAM_UNAVAILABLE` | yes |
| 4 | `GUARD_VIOLATION` | yes |
| 5 | `CHECKSUM_MISMATCH` | yes |
| 6 | `UPDATER_RESIDUAL` | yes |
| 7 | `UPSTREAM_CONFLICT` | yes |
| 8 | typed not-ready verdict | no |

Classified failures are written as a fragment when the command accepts
`--failure-out`; the workflow prefers the site fragment over its job-level
fallback.

### Failure-code table

The single policy table (`packaging/internal/report`) is copied onto each
record by `report`: code,
`class`, `retryable`, and `retry_after_seconds` (null unless set). The API
ignores these CI verdict fields; `retry-plan` reads them.

| Code | Class | Retryable | `@retry_after_seconds` |
| --- | --- | --- | --- |
| `UPSTREAM_UNAVAILABLE` | transient | true | null |
| `UPSTREAM_CONFLICT` | transient | true | 60 |
| `TOOLCHAIN_DOWNLOAD` | transient | true | null |
| `PUBLISH_FAILED` | transient | true | null |
| `PIN_CASK_FAILED` | transient | true | null |
| `UNCLASSIFIED` | infra | true | 300 |
| `BUILD_FAILED` | transient | true | null |
| `MISSING_PAYLOAD_LIB` | permanent | false | null |
| `SMOKE_FAILED` | permanent | false | null |
| `UPDATER_RESIDUAL` | permanent | false | null |
| `ARTIFACT_MISSING` | permanent | false | null |
| `GUARD_VIOLATION` | permanent | false | null |
| `CHECKSUM_MISMATCH` | permanent | false | null |
| `USAGE` | config | false | null |
| `DESCRIPTOR_INVALID` | config | false | null |
| `UNKNOWN_APP` | config | false | null |

## 3. Wire formats and files

### 3.1 `metadata.json`

Object keys, exact names: `package`, `version` (Debian version pattern,
single line), `architecture` (`amd64`|`arm64`), `repositoryPath`
(relative, no `..`, non-empty), `sha256` (64 lowercase hex), `size`
(positive integer ≤ 512 MiB), `repository` (https URL), `path` (string or
null; payload path when downloaded, null in metadata-only). Written pretty JSON
with trailing newline, atomically (`0600`). Read validation rejects
malformed docs with exit 1.

### 3.2 Run record (`tapbuild report`)

Pretty JSON, two-space indent + trailing newline, atomic write (`0600`) to
`--output`; stdout is that path. Keys: `event_id`, `request_id`, `app`,
`phase`, optional `reason` (only on `skipped`; currently `not-ready`),
`run_id`, `run_attempt`, `stage`, optional failure fields `code`,
`class`, `retryable`, `retry_after_seconds`, `message`,
`resolved_version`, `cask_version`, `finished_at` (RFC 3339 UTC string),
optional `evidence` map.

- Phases: `accepted`, `succeeded`, `failed`, `skipped`. Stages: `plan`,
  `detect`, `toolchain`, `build`, `publish`, `pin-cask`.
- `failed` requires `--code`; non-failed carries no code; `--reason` only
  on `skipped`. `--code` must be in the failure table.
- `app` must match the app-id pattern `^[a-z0-9][a-z0-9-]{0,63}$`.
- `event_id` is a UUID; omitted mints a fresh UUID (tests pass `--event-id`);
  `request_id` is optional/null or matches the correlation-id shape
  (`^[A-Za-z0-9][A-Za-z0-9._:-]*$`, ≤128 chars); empty string counts as
  absent. It is redacted to null in the public copy.
- Versions are single-line, ≤256 bytes; empty counts as null.
- `message` is single-line, clamped at 2048 bytes with the truncation marker;
  empty fails. Whole serialized body capped at 65536 bytes.
- `evidence` keys `^[a-z][a-z0-9_]*$`; values single-line (no CR/LF/NUL) and
  ≤256 bytes; serialized evidence map ≤4096 bytes; duplicate key is a usage
  error; empty map is omitted.
- `--public-output` must resolve to a different path than `--output`; it
  writes the same record with `request_id: null`.

Golden fixtures: `packaging/testdata/contract/run-report.json` and
`run-report-public.json` (only `request_id` differs; `finished_at` is
volatile).

### 3.3 Failure fragment

JSON object `{"code","message","stage"?,"evidence"?}` written atomically
(`0600`) to `--failure-out` (with a trailing newline). Sites may write
it directly; the CLI writes `code`/`message`/`evidence` on a classified
exception. Golden fixture: `packaging/testdata/contract/failure-fragment.json`
(produced by a `DescriptorError`, exit 1).

### 3.4 Descriptor

- The descriptor schema's authoritative shape is the Go model in
  `packaging/internal/descriptor/` (types, validation and semantic pass). The
  captured JSON Schema is `packaging/testdata/contract/descriptor-schema.json`;
  validation behavior over the current app/font corpus and negative fixtures is
  part of the contract.
- Directory is the kind: `packaging/apps/<app>/app.json` is `appimage`,
  `packaging/fonts/<app>/app.json` is `font`; id/cask/directory match and
  unknown fields are rejected. Defaults applied on load are visible in
  `descriptor-zed.json`. Field semantics are documented in
  `packaging/docs/descriptor.md`.
- CI projection lines are `descriptor-env-zed.env` and
  `descriptor-env-zed.output`.

### 3.5 Casks

- Casks are hand-authored Ruby files at `Casks/<cask>.rb`; the pipeline owns
  only version/checksum stanzas and agreement checks. Do not generate whole
  cask bodies during the rewrite.
- `readCask` requires exactly one `version "…"` stanza and either both
  per-arch checksum stanzas (`arm64_linux:` + `x86_64_linux:`) or one
  `sha256 "64hex"`. A single checksum with exactly one `depends_on arch:
  :<x86_64|arm64>` is a single-arch AppImage cask (URL must contain
  -<x86_64|aarch64>.AppImage); one without `depends_on arch` is a font cask;
  multiple arch guards are invalid.
- `updateCask` preserves all other formatting and requires each expected
  pattern exactly once; failed expectations fail instead of half-updating.
  `writeCask` writes atomically and preserves repo content mode `0644`.
- `checkCask` asserts descriptor/cask agreement: URL and asset name,
  binaries, icon size, desktop entry (rendered template or rewritten
  `caskDesktopEntry`), `desktopId` pre-rename removal, zap paths, arch
  guards; font casks forbid `app_image`/`binary`/`postflight_steps` and
  follow `channel` (`stable` requires livecheck; `prerelease` caveat and no
  livecheck).
- Golden fixtures: `cask-zed-before.rb` (copy of `Casks/zed.rb` at capture)
  and `cask-zed-after.rb` (set to version `1.33.1`, x86-64 sha `a`×64).

## 4. Build pipeline interface

Entry points and stage contract:

- Manual/local: `packaging/apps/<app>/build.sh` (shim) executes the Go
  binary `${TAPBUILD_BIN:-<tap>/packaging/bin/tapbuild} build --app <app-id>` and
  fails clearly when that binary is missing. Build the binary with
  `packaging/scripts/setup-tapbuild.sh`. Descriptor `sourceDir` is
  `packaging/apps/<app>` and `buildCommand` is enforced to be `./build.sh`. CI runs
  `bash -c "$BUILD_COMMAND"` from `sourceDir`.
- Go pipeline command: `tapbuild build --app <app-id> [--repo <root>]
  [--failure-out <path>]`. It embeds the Wayland-only hook from
  `packaging/internal/build/assets/wayland-only.hook`, keeps child
  environments token-free, and maps build failures to
  `ARTIFACT_MISSING`, `SMOKE_FAILED` and `MISSING_PAYLOAD_LIB`
  fragments (exit 1) alongside the existing classified codes.
- Stage order: init (load/validate descriptor, arch, dirs, guards)
  → resolve (writes `metadata.json`; pins `PACKAGE_VERSION`)
  → extract → stage → neutralize → render desktop → install icon → pack
  (stash host helpers, quick-sharun, restore host helpers, sidecar
  reconciliation, runtime-target links, libexec shim, `finalize`, `appDirLinks`,
  AppDir-entry links, appimagetool, desktop-name gate, smoke gate).
  The resolver token is never passed to child processes.
- Output AppImage naming: `<package>-<version>-<appimage_arch>.AppImage`
  (`dist/` by default; `DIST_DIR_OVERRIDE` overrides). Per-arch packaging:
  AppImage arch `x86_64` for amd64, `aarch64` for arm64.

Environment contract consumed by the pipeline/workflows:

| Variable | Meaning |
| --- | --- |
| `TARGET_ARCH` | Requested target arch spelling (`amd64`, `arm64`, `x86_64`, `aarch64`); defaults to the host Go architecture (`runtime.GOARCH`). |
| `PACKAGE_VERSION` | Requested/resolved version; required in the build pipeline. |
| `REQUESTED_VERSION` | Dispatch-requested version (fallback when `PACKAGE_VERSION` unset); if both are set they must match. |
| `GH_TOKEN` / `GITHUB_TOKEN` | GitHub API token; only resolve needs it, and it must be unset before extracting/running untrusted payloads. |
| `TAPBUILD_FAILURE_OUT` | Fragment path forwarded through resolve/neutralize/build failures; `tapbuild build` uses it when `--failure-out` is absent. |
| `TAPBUILD_BIN` | Go `tapbuild` binary path for the app `build.sh` shims; defaults to `<tap>/packaging/bin/tapbuild`. |
| `TAPBUILD_REPO_ROOT` | Tap checkout root; workflows set it in `setup-packaging` so `tapbuild` resolves descriptors from a `source/` working directory too. |
| `WORK_DIR_OVERRIDE`, `DIST_DIR_OVERRIDE`, `APPIMAGE_APPDIR_OVERRIDE` | Absolute path overrides validated by the build workspace. |
| `APPIMAGETOOL` | Path to pkgforge uruntime appimagetool. |
| `SQUASHFS_METADATA_SIDECAR` | Passed to appimagetool; defaults to `1` when unset or empty (mirroring quick-sharun), set `0` to omit the SquashFS metadata sidecar; descriptor `quickSharun.env` may override. |
| `SMOKE_TIMEOUT` (default 20 s), `SMOKE_DEFUNCT_SECONDS` (default 3 s) | Smoke-gate timeouts; ignored defunct process names come from descriptor `smoke.ignoreDefunct`. |

External tools the build pipeline invokes: `dpkg-deb`, `tar`, `unzip`,
`gpg`/`gpgv`, `quick-sharun` and `get-debloated-pkgs` (pinned in
`install-anylinux-tools.sh`), `APPIMAGETOOL`, `weston`, `xvfb-run`. The
repository shell scripts use `bash` for setup and CI helpers;
`tapbuild verify-builder-image` invokes `docker` (overridable with `DOCKER`). The
Go engine keeps external commands argument-driven with explicit environments
and timeouts.

**Repo-root resolution:**
`--repo` > `TAPBUILD_REPO_ROOT` > walk up from the working directory to a
directory containing `packaging/apps` and `Casks` > error. An installed
binary cannot anchor paths from its source location; callers (CI, shims,
local docs) pass/export the repo root explicitly.

## 5. API and workflow-facing contracts

- Endpoint: POST full run record to
  `https://api.edgarcnp.dev/v1/homebrew/tap/event`, authenticated with a
  fresh GitHub OIDC token per delivery attempt; audience `api.edgarcnp.dev`;
  token from `ACTIONS_ID_TOKEN_REQUEST_URL`/`ACTIONS_ID_TOKEN_REQUEST_TOKEN`.
  One token may deliver one body; retries reuse body and `event_id` with a new
  token. Only `refs/heads/main` and `workflow_dispatch` runs of
  `dispatch.yml` or `build.yml` (and `workflow_call` runs they invoke, including
  the reusable `build-appimage.yml`) are accepted by the API allowlist (a new
  workflow posting events needs the API allowlist extended first).
- Delivery is best-effort (`continue-on-error`) and must never fail a build;
  429/5xx retry with backoff capped 120 s, 401/413/415/422 permanent.
- `request_id` stays in the POSTed record and is redacted in the public
  artifact. `event_id` is fresh per report and stable across retries.
- Public artifact input for retry: `run-report-public.json` inside the
  `run-report-<app>` artifact; `retry-plan` reads verdict fields off it.
  The API owns readiness and re-asks after a not-ready skip; CI retry budget
  lives in Go (`MAX_ATTEMPTS=2`).
- Workflow-internal artifact names/step structure may change; the
  API/OIDC/wire contracts above do not.

## 6. Security invariants (covered by tests)

- Download protocol/host allow-list (final URL and every redirect hop in the
  Go client), HTTPS-only, HTTPS URL validation on metadata/repository refs.
- Size caps (512 MiB payload), idle body timeout, single-attempt fetch (retry
  budget belongs to the API/retry workflow), atomic writes, no trust in
  digestless payloads (not-ready).
- Constant-time digest comparison; SHA-256 payload verification; SHA-512
  cross-check on electron-builder update yml; detached Mozilla signature
  verified with `gpgv` against pinned key/fingerprint before hashing.
- Path containment for metadata/keys/descriptor paths/AppDir targets;
  single-line validation for values that reach shell/CI/records; ELF arch
  assertions; ELF-guarded host-helper and wrapper handling; symlink/hardlink
  safety (refuse unexpected ownership, do not follow dest on restore).
- Descriptor-declared updater neutralization then residual scan (severity
  error fails build; warning records); launcher/desktop root-name gate; smoke
  gate fails on loader errors and stuck/defunct children, Wayland headless
  compositor vs Xvfb for `waylandOnly: false`, a private `HOME` and
  `XDG_RUNTIME_DIR` owned by the build user, `--no-sandbox` only for
  `waylandBackend: "electron"`.
- Token dropped before extracting or running third-party code; redaction of
  `request_id` in public artifacts; report evidence/message bounds enforced
  at the source; no secrets in logs or error messages.
