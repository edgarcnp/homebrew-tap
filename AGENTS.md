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
- TypeScript runs directly on Bun — no build step. The descriptor schema is
  plain **Zod**, so `bun install` is required and `packaging/bin/fbr.ts` is the
  only process entry point. `zod` is the runtime dependency; `typescript` and
  `@types/bun` are dev-only. Adding another dependency is a decision, not a
  convenience.
- `packaging/lib/` is a library with no import-time side effects;
  `lib/cli.ts` composes the CLI. `lib/descriptor/` owns the `app.json` schema,
  its validation and the generated JSON Schema. The descriptor has two kinds:
  `appimage` (the default, so a descriptor that omits `kind` keeps loading) and
  `font` (no build, no AppDir). The descriptor's directory **is** its kind —
  `apps/` holds `appimage`, `fonts/` holds `font`, and a mismatch fails
  validation. `fbr list-apps --kind appimage` is what the build matrix and the
  dispatch plan read, and the API's discovery scans `packaging/apps/` only, so
  a font is not something it can dispatch.
- Cask versions and checksums are produced by this pipeline, never by hand.

## Layout

| Path | What lives there |
| --- | --- |
| `Casks/<app>.rb` | the cask: version and `sha256` pinned |
| `packaging/apps/<app>/` | `app.json` descriptor, plus a `build.sh` shim, templates and key material for an AppImage app |
| `packaging/fonts/<app>/` | `app.json` descriptor for a font app: no shim, no templates, nothing to build |
| `packaging/bin/fbr.ts` | the CLI entry point; `packaging/lib/{core,descriptor,pipeline,advisories,shell}/` its library |
| `packaging/builder/` | the pinned builder image: `Dockerfile`, `pins.json` (the ref the build job reads) |
| `packaging/lib/shell/` | the bash pipeline the build runs |
| `packaging/tests/` | unit suite, mirroring `lib/` |
| `packaging/scripts/` | repo tooling: `check-style.sh`, `style.sh`, `install-anylinux-tools.sh`, `pin-builder-image.sh` |
| `.github/workflows/`, `.github/actions/` | build, publish, dispatch, tests, cask pinning |
| `dist/` | build output, gitignored |

## Prerequisites

- `bun` 1.4.5 (the version CI pins), `shellcheck`, `gnupg` (`gpg`/`gpgv` for
  the Mozilla detached-signature tests), and a Homebrew install for `brew
  style` and `brew audit`.
- JS dependencies: `bun install --frozen-lockfile --ignore-scripts` (Zod is a
  runtime dependency; the CLI needs `node_modules`).
- A *local AppImage build* additionally needs an Arch Linux system or the
  pkgforge container, plus `jq`, `dpkg-deb`, `gpg`/`gpgv`, `quick-sharun` on
  `PATH` and `APPIMAGETOOL` pointing at the uruntime `appimagetool`. See "Local
  run" in `packaging/README.md`. Most changes do not need a full build.

## Checks

Run these before committing. CI runs the same set on every PR and every main
push (`.github/workflows/tests.yml`), so skipping them locally only moves the
failure to CI.

```sh
bun install --frozen-lockfile --ignore-scripts  # once
bun run typecheck                               # tsc --noEmit, strict
bun run test                                    # unit suite
bun run check:tools                             # descriptors, schema and casks load
bun run style                                   # brew style over authored files (excludes node_modules)
packaging/scripts/check-style.sh                # everything above plus brew audit per cask
```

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

### TypeScript and tests

- Strict `tsc --noEmit` (TypeScript 6 + Zod); the CLI rejects unknown or
  duplicate flags with exit 2 rather than ignoring them.
- Tests use Bun's runner (`bun test`) over `node:test`, live in `packaging/tests/`
  beside the group they cover, and must stay deterministic: the HTTP suites
  bind a local `127.0.0.1` server and every other URL in the tests is a string
  fixture. Do not add a test that reaches the real network.
- Cover the failure path, not only the happy path. Classified failures exit 3
  (upstream unavailable), 4 (guard), 5 (checksum), 6 (updater residue), 7
  (upstream conflict) and write a `--failure-out` fragment; everything else
  exits 1 / UNCLASSIFIED. A new code needs a site, a record entry and coverage
  — the contract tests scan the emission shapes.

## Making changes

- Smallest diff that does the job: no drive-by refactors, reformatting, renames
  or dependency bumps inside a change that does not need them.
- Adding an app needs three things — descriptor, desktop template plus a
  four-line `build.sh`, and a cask with placeholder checksums. The build matrix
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
  `~/.cache/opencode`, `~/.pi`) or another app's profile
  (`~/.config/ai.opencode.desktop`); list those shared paths in the app README
  and the cask caveat.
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
  `appimagetool` versions, and the digests in `install-anylinux-tools.sh` are
  Renovate's. Do not re-pin or tidy them.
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
  `packaging/lib/pipeline/retry.ts`; do not add a second retry path or move the
  budget into another workflow.

## CI map

| Workflow | What it does |
| --- | --- |
| `tests.yml` (`brew test-bot`) | push/PR gate: typecheck, tests, tool check, shellcheck, actionlint, `brew style`/`audit`, tap syntax, plus a production-dependency tool job |
| `pipeline-smoke.yml` | manual build-only gate: one app per artifact/payload family, no release or cask changes |
| `cleanup.yml` | manual, dry-run-first deletion of releases outside every current AppImage tag prefix, with their assets and tags |
| `build.yml` | build one app or all of them; the app list comes from the AppImage descriptors (`list-apps --kind appimage`) |
| `build-appimage.yml` | the reusable per-app build (container, toolchain, pack, smoke test) |
| `retry.yml` | on completion of a build run, re-runs it when the run record says a failure is retryable; opens an issue otherwise |
| `builder.yml` | rebuilds the `fbr-builder-base` image on Dockerfile changes and weekly, then pins it and prunes older versions, keeping the newest three |
| `dispatch.yml` | entry point for API-dispatched builds (`request_id`, `app`, `version`); the run posts its own `accepted` report |
| `cask-smoke.yml` | installs and smoke-tests the casks on push to `main` and weekly, checks each app left exactly one desktop entry, and checks a font cask installed its files |
| `publish.yml` (`brew pr-pull`) | pulls and publishes a named PR |
| `autobump.yml` (`brew bump`) | Homebrew's autobump, triggered only when the workflow file itself changes; inert on a cask-only tap |

## Where to read more

- [`README.md`](README.md) — installing, uninstalling, requirements, the cask
  table.
- [`packaging/README.md`](packaging/README.md) — the pipeline itself.
- `packaging/apps/<app>/README.md` — per-app build notes where an app has any.
