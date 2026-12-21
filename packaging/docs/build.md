# Build

## Pipeline stages

The Go pipeline (`tapbuild build --app <app>`, invoked by the `apps/<app>/build.sh` shim) runs:

1. **init** — load and validate the descriptor, resolve the architecture
   (`TARGET_ARCH` → `amd64`/`arm64` + the AppImage arch), set up the scratch and
   AppDir directories with path guards.
2. **resolve** — `tapbuild resolve` asks the app's artifact for the **requested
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
5. **neutralize** — `tapbuild neutralize` disables the app's own updater, then
   asserts no updater endpoint survived.
6. **render + icon** — `tapbuild render-desktop` (literal substitution, no `sed`)
   writes the entry at the AppDir root under the launcher name (`desktopId`,
   else the cask token) and the pipeline copies it to
   `share/applications/<launcher>.desktop`; the descriptor's icon goes into the
   hicolor tree. The root name is the one that reaches a user: Homebrew's
   `app_image` artifact installs every root `*.desktop`, so a second name there
   is a second launcher.
7. **pack** — stashes `hostHelpers` outside the AppDir, runs `quick-sharun`
   (generates AppRun, bundles the runtime closure including glibc and ld-linux),
   restores `hostHelpers`, reconciles sharun sidecars, re-points
   `quickSharun.targets` at their `bin/<name>` wrappers, adds the bundled-loader
   shim for a bundle's `libexec/` binaries, runs `tapbuild finalize` (AppDir
   `.env` + runtime hook), creates the descriptor's `appDirLinks` and links
   AppDir entries, removes any stale output and runs pkgforge `appimagetool`,
   then the desktop-entry gate (the packed image's root must carry
   `<launcher>.desktop` and nothing else) and the smoke test. A closure that
   needs a soname the build environment does not carry aborts as
   `MISSING_PAYLOAD_LIB`, and the record names the sonames it could not resolve.

## Build model

Builds run in the pinned base builder image (`packaging/builder/Dockerfile`):
`ghcr.io/edgarcnp/tapbuild-base`, one Arch environment carrying the shared
toolchain, including the Go toolchain that builds `tapbuild`. Pack-time libraries an app needs beyond it are declared in the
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
  the `appimagetool` invocation (so no zsync updater feed is embedded). Because
  that invocation is separate from `quick-sharun`, the pack stage mirrors
  `quick-sharun`'s `SQUASHFS_METADATA_SIDECAR=1` default in appimagetool's
  environment; set `SQUASHFS_METADATA_SIDECAR=0` in the environment or the
  descriptor's `quickSharun.env` to omit the 128 KiB SquashFS metadata
  sidecar.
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

## Verification model

Each check lives in one place:

- **Hosts** — every download validates the initial URL and every redirect hop's
  protocol and host against a pinned allow-list. GitHub asset hosts come from
  one shared list, so an artifact resolver cannot forget an edge host.
- **Content** — size caps, a SHA-256 for every payload, a SHA-512 cross-check
  for the AppImage update yml, and a detached-signature verification for the
  Mozilla release tarball, with constant-time digest comparison and atomic
  writes. A payload with no digest is not-ready, never downloaded on trust.
- **Paths** — metadata and key paths stay inside their output directory (or, for
  keys, inside the repo); descriptor paths are repo-relative.
- **Updaters** — descriptor-declared, then verified: a survivor declared
  `severity: error` fails the build, while a `warning` scan records it instead
  (opencode-desktop and wfhelper intentionally leave inert copies behind).
- **Casks** — one parser reads `Casks/*.rb`; `tapbuild cask --action check` asserts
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
  compositor after the window. The app also gets a private `HOME` and
  `XDG_RUNTIME_DIR` owned by the build user: Firefox's startup check refuses a
  root session whose `$HOME` or `$XDG_RUNTIME_DIR` belongs to another uid, and
  a CI container runs the build as root over a runner-owned `/github/home`.
  An app that opted out (`waylandOnly: false`) is
  given an Xvfb display instead, so the gate keeps starting it rather than
  watching it refuse a compositor it never asked for. A descriptor's
  `smoke.ignoreDefunct` skips a known upstream leak by process name; every
  other defunct child still fails. It passes `--no-sandbox` only to an app that
  declares `waylandBackend: "electron"` — the descriptor's own statement that
  the toolkit is Chromium, whichever way its payload was staged — because a
  native bundle rejects the flag and exits before it starts, which would make
  the gate vacuous. The release pins the AppImage SHA-256 back into the cask.
- **The installed launcher** — `cask-smoke.yml` installs every cask and runs
  `tapbuild check-desktop-entries`, which requires exactly one
  entry in the applications directory for that app: the artifact's entry and
  the cask's postflight entry must be the same file. The build gate asserts
  the root name; this one asserts what a user's desktop actually received.

## Local run

```sh
packaging/scripts/setup-tapbuild.sh .
TARGET_ARCH=amd64 PACKAGE_VERSION=1.137.0 packaging/apps/vscode/build.sh
```

`setup-tapbuild.sh` builds `packaging/bin/tapbuild` with the repository's Go version;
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
