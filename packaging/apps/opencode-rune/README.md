# opencode-rune

Descriptor: [`app.json`](app.json). Shared stages and the field reference are in
the [pipeline README](../../README.md).

Built from OpenCode (Rune)'s GitHub release `.deb`
([`anomalyco/opencode-rune`](https://github.com/anomalyco/opencode-rune)): the
Linux x64 package is staged and repacked as this tap's AppImage. Rune is the
Rust rewrite of the OpenCode desktop client, and upstream publishes only a dev
channel (`0.0.0-dev-<n>`).

## App-specific

- **Version source** — `github-release` against
  `anomalyco/opencode-rune`: the release tag `v<version>` must carry
  `OpenCode-Rune-{version}-linux-x64.deb` with a published SHA-256 digest and
  size. A missing tag, asset or digest is a typed not-ready. The requested
  version is the dev channel's `0.0.0-dev-<n>`.
- **Release watch** — `atom` over the same repository's releases feed, whose
  titles are `OpenCode (Rune) <version>`; capture group 1 is `0.0.0-dev-<n>`.
  The cask starts at `0.0.0`, so the first watcher tick dispatches the newest
  dev release; `repo` stays `anomalyco/opencode-rune` for the API's watcher.
- **Release line** — the tap tags Rune builds `opencode-rune-v<version>`, and
  the cask token is `opencode-rune`. The previous Electron line's
  `opencode-desktop-v2.x` releases are orphans for the release cleanup
  workflow; separating the prefix also keeps them out of the 3-newest publish
  prune, which sorts by dpkg and would otherwise rank `2.4.3` above
  `0.0.0-dev-524`.
- **Renamed from `opencode-desktop`** — there is no automatic cask migration.
  Uninstall the old cask without `--zap` to keep Rune's profile, then install
  this one; the postflight removes the old desktop entry and icon.
- **Payload** — `deb-files`: `usr/bin/opencode-rune` into `AppDir/bin`, and
  `usr/share/opencode-rune` into `AppDir/share/opencode-rune`, where the
  binary's `../share/opencode-rune` lookup finds `opencode-cli`, its version
  file and the AppArmor profile. The tree is outside `bin/`, so quick-sharun
  leaves the CLI host-runnable and `hostHelpers` is not needed.
- **Desktop entry and icon** — rendered from
  `templates/opencode-rune.desktop`: `Exec=opencode-rune`,
  `StartupWMClass=opencode-rune`, and the `x-scheme-handler/opencode-rune`
  scheme; the cask exposes the AppImage as `opencode-rune` and writes its
  own entry under the cask token. The icon is the deb's `opencode-rune.png`.
- **Updater** — Linux packages are manual, the binary disables its updater
  under Linux and the deb ships no `app-update.yml`, so the descriptor declares
  no updater block. The browser and Office engines are downloaded at runtime
  from `anoma.ly` and verified there; neither is part of the image.
- **Runtime** — `waylandBackend: "auto"`: the winit window follows
  `WAYLAND_DISPLAY`. `fix-namespaces.hook` stays for the CEF browser engine's
  user namespace.

## Runtime state

Rune keeps its own profile under XDG: settings in `~/.config/rune-opencode`,
the database and the bundled CLI copies in `~/.local/share/rune-opencode`,
caches in `~/.cache/rune-opencode`, and logs in `~/.local/state/rune-opencode`.
The browser and Office engines share `co.anomaly.opencode` under `~/.config`,
`~/.local/share`, `~/.local/state` and `~/.cache` with every Rune app, so the
cask's zap removes both sets.

The bundled `opencode` CLI and a standalone `opencode` install share
`~/.config/opencode`, `~/.local/share/opencode`, `~/.local/state/opencode`,
`~/.cache/opencode` and `~/.opencode`; the cask's zap leaves those alone, as it
does OpenCode Desktop's `~/.config/ai.opencode.desktop` profile, which Rune
only reads. A future cask that bundles another binary follows the same rule:
zap the cask's own directories, never the bundled binary's shared state.

Upstream versions are used verbatim.

## Local run

`PACKAGE_VERSION` is the requested version and is required; the build fails if
the resolved version differs (CI always sets it).

```sh
TARGET_ARCH=amd64 PACKAGE_VERSION=0.0.0-dev-524 ./build.sh
```
