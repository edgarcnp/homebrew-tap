# opencode-desktop

Descriptor: [`app.json`](app.json). Shared stages and the field reference are in
the [pipeline README](../../README.md).

Built from the `.deb` served by OpenCode's v2 desktop update API
(`https://opencode.ai/update/api/latest/desktop/opencode`), which publishes the
version and each asset's SHA-256 and size. Since 2.6.0 the package is OpenCode's
native Rust desktop client (Rune).

## App-specific

- **Version source** — `update-manifest`: the pinned manifest returns
  `{version, metadata: {files: {name: {url, sha256, size}}}}`. The resolver picks
  the `opencode-desktop-linux-{arch}.deb` entry, requires the URL to sit on
  `opencode.ai` and to carry the exact version as a download-path segment, and
  verifies the download against the manifest digest. `--metadata-only` resolve
  needs no download.
- **Release watch** — the same manifest, declared with `format: "json"` and
  `versionField: "version"`, so the API's dispatch signal and the tap's artifact
  resolve read one version instead of the pre-v2 GitHub releases feed (which
  still publishes 1.x tags). The tap never reads the watch block itself.
  `repo` stays `anomalyco/opencode` for the API's watcher.
- **Payload** — `deb-files`: `usr/bin/opencode` into `AppDir/bin`, and
  `usr/share/opencode` into `AppDir/share/opencode`, where the binary's
  `../share/opencode` lookup finds `opencode-cli`, its version file and the
  AppArmor profile. The tree is outside `bin/`, so quick-sharun leaves the CLI
  host-runnable and `hostHelpers` is not needed.
- **Desktop entry and icon** — rendered from
  `templates/opencode-desktop.desktop`: `Exec=opencode`,
  `StartupWMClass=ai.opencode.desktop`, and the `x-scheme-handler/opencode`
  scheme; the cask exposes the AppImage as `opencode-desktop` and writes its
  own entry under the cask token. The icon is the deb's
  `usr/share/icons/hicolor/128x128/apps/opencode.png`.
- **Updater** — the native build ships no `app-update.yml`; the AppDir `.env`
  sets `OPENCODE_DISABLE_AUTOUPDATE=1` so updates come via Homebrew only. The
  residual scan stays at `severity: warning`: the update API URL is embedded in
  the browser engine downloader and the bundled CLI and cannot be removed.
- **Runtime** — `waylandBackend: "auto"`: the native UI follows
  `WAYLAND_DISPLAY`. `fix-namespaces.hook` stays for the browser engine's user
  namespace.

## Runtime state

OpenCode Desktop keeps its profile under XDG: settings in
`~/.config/rune-opencode.stable`, the database and bundled CLI copies in
`~/.local/share/rune-opencode.stable`, caches in
`~/.cache/rune-opencode.stable`, and logs in
`~/.local/state/rune-opencode.stable`. The browser and Office engines share
`co.anomaly.opencode` under `~/.config`, `~/.local/share`, `~/.local/state`
and `~/.cache`, so the cask's zap removes both sets. The zap also removes the
legacy Electron profile under `~/.config/ai.opencode.desktop`,
`~/.local/share/ai.opencode.desktop` and `~/.cache/ai.opencode.desktop`.

The bundled `opencode` CLI and a standalone `opencode` install share
`~/.config/opencode`, `~/.local/share/opencode`, `~/.local/state/opencode`,
`~/.cache/opencode` and `~/.opencode`; the cask's zap leaves those alone.

Upstream versions are used verbatim.

## Local run

`PACKAGE_VERSION` is the requested version and is required; the build fails if
the resolved version differs (CI always sets it).

```sh
TARGET_ARCH=amd64 PACKAGE_VERSION=2.6.0 ./build.sh
```
