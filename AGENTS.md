# AGENTS.md — edgarcnp/homebrew-tap

A starting point for anyone who lands in this repository and has not been here
before, whether they are reading it by hand or through an automated assistant.
It covers what the repo is, how it is organized, how to verify a change, and
what belongs to automation rather than to you.

This file is a map, not the terrain: where it and the code disagree, the code
wins and this file is stale — say so instead of following it.

The deep reference is [`packaging/README.md`](packaging/README.md): the layout,
every descriptor field, the artifact kinds, the `fbr` CLI, the run record, the
verification and build models, and the steps for adding an app. Read the
section you are about to change rather than guessing at it.

## What this repo is

A Homebrew tap of **Linux-only** casks, each shipping an AppImage built by the
toolchain in `packaging/`, plus one font cask installed straight from its
upstream release. One pipeline serves every app — what differs per app is
**data** (`packaging/apps/<app>/app.json`, or `packaging/fonts/<app>/app.json`
for a font), never a forked script.

- The app id is one string end to end: directory name, `id`, `cask`,
  `assetPrefix`, and `Casks/<app>.rb`. A font cask carries Homebrew's `font-`
  prefix in the same string, because that is what the cask is called upstream.
- Every AppImage cask is amd64-only: one `x86_64` AppImage each, and
  `depends_on arch: :x86_64` refuses the install on arm64 up front. A font cask
  is the exception by design: one archive serves every architecture, so it pins
  one `sha256` and no arch.
- The packaging engine is a Go binary, `fbr`, built from `packaging/cmd/fbr` by
  `packaging/scripts/setup-fbr.sh` (which downloads the pinned Go toolchain
  through `install-go.sh` when no matching `go` is on `PATH`). Workflows and
  the app `build.sh` shims call that binary. Go types are the descriptor source
  of truth, and `fbr descriptor-schema` generates the JSON Schema from them.
  Adding a Go dependency is a decision, not a convenience.
- `packaging/internal/` is a library with no import-time side effects;
  `internal/commands/` composes the CLI. `internal/descriptor/` owns the
  `app.json` types, validation and generated JSON Schema. The descriptor has
  two kinds:
  `appimage` (the default, so a descriptor that omits `kind` keeps loading) and
  `font` (no build, no AppDir). The descriptor's directory **is** its kind —
  `apps/` holds `appimage`, `fonts/` holds `font`, and a mismatch fails
  validation. `fbr list-apps --kind appimage` is what the build matrix and the
  dispatch plan read, and the API's discovery scans `packaging/apps/` only, so
  a font is not something it can dispatch.
- The legacy TypeScript stack (`packaging/bin/fbr.ts`, `packaging/lib/`) stays
  runnable and tested during the rewrite; workflows no longer call it, and
  Phase 5 removes it. `zod` is its runtime dependency; `typescript` and
  `@types/bun` are dev-only.
- Cask versions and checksums are produced by this pipeline, never by hand.

## Layout

| Path | What lives there |
| --- | --- |
| `Casks/<app>.rb` | the cask: version and `sha256` pinned |
| `packaging/apps/<app>/` | `app.json` descriptor, plus a `build.sh` shim, templates and key material for an AppImage app |
| `packaging/fonts/<app>/` | `app.json` descriptor for a font app: no shim, no templates, nothing to build |
| `packaging/cmd/fbr/`, `packaging/internal/` | Go CLI entry point and library: `cli`, `commands`, `core`, `descriptor`, `artifact`, `build`, `cask`, `gate`, `report`, `retry`, `release`, `ci` |
| `packaging/bin/fbr` | built Go binary (gitignored; `packaging/scripts/setup-fbr.sh` writes it) |
| `packaging/lib/` | legacy TypeScript library and bash pipeline (until Phase 5) |
| `packaging/builder/` | the pinned builder image: `Dockerfile`, `pins.json` (the ref the build job reads) |
| `packaging/tests/` | legacy TypeScript suite; Go tests live beside their packages |
| `packaging/scripts/` | repo tooling: `setup-fbr.sh`, `install-go.sh`, `check-tools.sh`, `check-style.sh`, `style.sh`, `install-anylinux-tools.sh`, `pin-builder-image.sh` |
| `.github/workflows/`, `.github/actions/` | build, publish, dispatch, tests, cask pinning (`setup-packaging`, `import-gpg`, `update-cask`, `deliver-report`) |
| `dist/` | build output, gitignored |

## Prerequisites

- `bun` 1.4.5 (the version CI pins, for the legacy TypeScript suite),
  `shellcheck`, `gnupg` (`gpg`/`gpgv` for the Mozilla detached-signature
  tests), and a Homebrew install for `brew style` and `brew audit`.
- Go 1.27.5 (pinned by `packaging/scripts/install-go.sh`; `setup-fbr.sh`
  downloads it when no matching `go` is on `PATH`). Build the CLI with
  `packaging/scripts/setup-fbr.sh .` — it writes `packaging/bin/fbr`, which
  workflows and the app `build.sh` shims call.
- JS dependencies for the legacy TypeScript stack:
  `bun install --frozen-lockfile --ignore-scripts`.
- A *local AppImage build* additionally needs an Arch Linux system or the
  pkgforge container, plus `dpkg-deb`, `gpg`/`gpgv`, `quick-sharun` on
  `PATH`, `weston`/`xvfb-run` for the smoke gate and `APPIMAGETOOL` pointing
  at the uruntime `appimagetool`. See "Local run" in `packaging/README.md`.
  Most changes do not need a full build.

## Checks

Run these before committing. CI runs the same set on every PR and every main
push (`.github/workflows/tests.yml`), so skipping them locally only moves the
failure to CI.

```sh
packaging/scripts/setup-fbr.sh .                # build Go fbr (downloads pinned Go if needed)
(cd packaging && test -z "$(gofmt -l .)" && go vet ./... && go test ./...)
bun install --frozen-lockfile --ignore-scripts  # once, legacy TypeScript tests
bun run typecheck                               # tsc --noEmit, strict (legacy TS)
bun run test                                    # legacy TS unit suite
packaging/scripts/check-tools.sh                # fbr check --all: descriptors, schema and casks
bun run style                                   # brew style over authored files (excludes node_modules)
packaging/scripts/check-style.sh                # everything above plus brew audit per cask
```

The Go gates use the pinned Go 1.27.5; when `setup-fbr.sh` had to download it,
put that toolchain's `bin` on `PATH` for the `go` commands (or install Go
1.27.5 yourself).

`packaging/scripts/check-style.sh` is the whole gate in one command, and can be
installed as a pre-push hook:

```sh
ln -sf ../../packaging/scripts/check-style.sh .git/hooks/pre-push
```

Take commands from this file, `package.json`, or the workflows — not from
memory or habit.

### Shell specifics

- `brew style` is the authority, not bare `shfmt`. Homebrew runs shfmt and then
  re-wraps `then`/`do` onto their own line, so write `if ...` newline `then`.
  Running `shfmt -w` directly collapses them and fights the same check.
- shfmt wants no space after a redirect: `>"${file}"`, not `> "${file}"`.
- `shellcheck` runs with `-x -P packaging` so the sourced libraries resolve.
- 2-space indent, LF, final newline, no trailing whitespace (`.editorconfig`;
  markdown is exempt from trailing-whitespace trimming).

### Go, TypeScript and tests

- The Go CLI rejects unknown or duplicate flags with exit 2 rather than
  ignoring them. Go tests use the standard `testing` package, live beside their
  packages as `*_test.go`, and must stay deterministic: the HTTP suites bind a
  local `127.0.0.1` server and every other URL in the tests is a string
  fixture. Do not add a test that reaches the real network. `gofmt -l .` must
  be empty and `go vet ./...` clean.
- The legacy TypeScript stack keeps strict `tsc --noEmit` (TypeScript 6 + Zod)
  and its Bun runner (`bun test` over `node:test`) suite in
  `packaging/tests/` until Phase 5 removes it.
- Cover the failure path, not only the happy path. Classified failures exit 3
  (upstream unavailable), 4 (guard), 5 (checksum), 6 (updater residue), 7
  (upstream conflict) and write a `--failure-out` fragment; everything else
  exits 1 / UNCLASSIFIED. A new code needs a site, a record entry and coverage
  — the contract tests scan the emission shapes.

## Making changes

- Smallest diff that does the job: no drive-by refactors, reformatting, renames
  or dependency bumps inside a change that does not need them.
- Adding an app needs three things — descriptor, desktop template plus a
  `build.sh` shim (copy an existing one; it execs the Go `fbr build --app
  <app>`), and a cask with placeholder checksums. The build matrix
  and dispatch route read the descriptor directory, so no workflow edit. A font
  app needs two: `packaging/fonts/<app>/app.json` and a cask with a real pin,
  since no release here produces one. `packaging/README.md` has both shapes.
- Keep the docs true when behavior changes: descriptor fields, artifact kinds,
  CLI flags and gates belong in `packaging/README.md`; the root README's app
  and font cask tables stay complete and sorted by cask name.
- **Cask zap stanzas** remove only what the cask owns: the app's own config,
  data, cache and state directories, the desktop entry and icon the postflight
  writes, and any autostart entry the app creates. Never zap a path a bundled
  helper shares with a standalone install (`~/.opencode`,
  `~/.config/opencode`, `~/.local/share/opencode`, `~/.local/state/opencode`,
  `~/.cache/opencode`, `~/.pi`) or another app's profile; list those shared
  paths in the app README and the cask caveat.
- Report findings outside the requested scope instead of fixing them.
- Homebrew/brew's contributor conventions are not this repo's: its
  `AGENTS.md` in the parent checkout is written for people sending patches
  upstream, and its rules on branching, commit prefixes and signing do not
  apply here. This tap commits to `main`, uses the `type(scope):` subjects its
  history already carries, and signs every commit with the maintainer's key.

## Automation you should not fight

- **Cask versions and checksums** — written by the pipeline
  (`.github/actions/update-cask` → `fbr cask --action set-version`), never
  hand-edited, and not Renovate's to bump. A font cask has no build, so it is
  re-pinned by hand from `fbr resolve --metadata-only` (the release's own
  digest) and `fbr cask --action set-version --sha256`; it never types a digest
  from a release page.
- **CI pins** — workflow `uses:` SHAs, container digests, the actionlint and
  `appimagetool` versions, the Go version and checksums in `install-go.sh`,
  and the digests in `install-anylinux-tools.sh` are Renovate's. Do not re-pin
  or tidy them.
- **`bun.lock`** — changes only alongside a deliberate dependency change.
- **Run-record delivery over OIDC** — a dispatched run posts `accepted` (from
  the `plan` job in `build.yml`), then one final `succeeded`/`failed`/`skipped`
  (from the `report` job in `build-appimage.yml`), to
  `api.edgarcnp.dev/v1/homebrew/tap/event` through
  `.github/actions/deliver-report`. Every attempt fetches a fresh GitHub OIDC
  token (audience `api.edgarcnp.dev`) from
  `ACTIONS_ID_TOKEN_REQUEST_URL`/`ACTIONS_ID_TOKEN_REQUEST_TOKEN`; a token may
  deliver one body, so a retry reuses the body and its `event_id` with a new
  token. The API accepts tokens only from `refs/heads/main`, `workflow_dispatch`
  runs whose workflow file is `dispatch.yml`, `build.yml` or
  `build-appimage.yml`: a new workflow that posts events needs the API's
  allowlist extended first. There is no shared secret to set or rotate. The
  delivery is best-effort (`continue-on-error`) on purpose: it must never fail
  a run. Do not remove the grants or the action.
- **Build retries** — `retry.yml` owns failures: it re-runs a completed run's
  failed jobs when the run record's verdict says the failure is retryable, and
  opens an issue when it is terminal. The API owns readiness and re-asks after
  a not-ready skip, so the tap does not re-run skips. The budget lives in
  `packaging/internal/retry/retry.go`; do not add a second retry path or move
  the budget into another workflow.

## CI map

| Workflow | What it does |
| --- | --- |
| `tests.yml` (`brew test-bot`) | push/PR gate: Go gates (`gofmt`, `go vet`, `go test`, `go build`), legacy TypeScript typecheck/tests, `fbr check --all`, shellcheck, actionlint, `brew style`/`audit`, tap syntax |
| `pipeline-smoke.yml` | manual build-only gate: one app per artifact/payload family, no release or cask changes |
| `cleanup.yml` | manual, dry-run-first deletion of releases outside every current AppImage tag prefix, with their assets and tags |
| `build.yml` | build one app or all of them; the app list comes from the AppImage descriptors (`fbr ci plan-apps`) |
| `build-appimage.yml` | the reusable per-app build (pinned container with the Go toolchain, `fbr ci` detection/gating, Go build pipeline, pack, smoke test) |
| `retry.yml` | on completion of a build run, re-runs it when the run record says a failure is retryable; opens an issue otherwise |
| `builder.yml` | rebuilds the `fbr-builder-base` image (Go toolchain included) on Dockerfile/tool-script changes and weekly, then pins it and prunes older versions, keeping the newest three |
| `dispatch.yml` | entry point for API-dispatched builds (`request_id`, `app`, `version`); the run posts its own `accepted` report |
| `cask-smoke.yml` | installs and smoke-tests the casks on push to `main` and weekly, checks each app left exactly one desktop entry, and checks a font cask installed its files |
| `publish.yml` (`brew pr-pull`) | pulls and publishes a named PR |
| `autobump.yml` (`brew bump`) | Homebrew's autobump, triggered only when the workflow file itself changes; inert on a cask-only tap |

## Where to read more

- [`README.md`](README.md) — installing, uninstalling, requirements, the cask
  table.
- [`packaging/README.md`](packaging/README.md) — the pipeline itself.
- `packaging/apps/<app>/README.md` — per-app build notes where an app has any.
