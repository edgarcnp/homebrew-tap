# little-genius

Descriptor: [`app.json`](app.json). Shared stages and the field reference are in
the [pipeline README](../../README.md).

[Little Genius](https://lg.avakot.org) is a Tauri app (the Soulframe companion)
that ships Linux builds for x64 only as an amd64 `.deb`. There is no atom feed
and no GitHub releases page — the artifact and the release-watch feed read the
same pinned JSON manifest (`https://api.avakot.org/lg/manifest.json`).

## App-specific

- **Version source** — `avakot`, the provider-specific manifest artifact in
  `advisories/custom/`: the top-level `version` plus
  `artifacts.linux_x86_64_deb = {version, url, sha256}`. Both the manifest
  version and the per-entry `version` must equal the requested version. The
  `.deb` URL is static (no version segment) and no size is published, so the
  size is measured from the verified download — including in `--metadata-only`
  mode.
- **Watch** — `format: "json"` with `versionField: "version"`: the watcher reads
  the same manifest and treats the top-level version as a single-entry feed.
  Requires the API's JSON-feed support (the watcher was atom-only).
- **Single-arch** — `architectures: ["amd64"]`: the only linux target upstream
  ships. The cask pins one `sha256` and `depends_on arch: :x86_64`; CI builds,
  publishes and checks amd64 only.
- **Icon** — the upstream 512x512 PNG is 155 KB, which overflows
  appimagetool's fixed 128 KiB SquashFS metadata sidecar (`.DirIcon`), so the
  descriptor selects the upstream 256x256 PNG instead.
- **Payload** — `deb-files`: `usr/bin/little-genius` and
  `usr/bin/lg-linux-compat` are staged side by side into `AppDir/bin`, which is
  also where the app looks for its helper ("not found next to the app" is its
  own fallback path). Both binaries are cask `binaryTargets`.
- **webkit2gtk** — the main binary links `libwebkit2gtk-4.1` and GTK 3, so
  `buildPackages` installs the webkit2gtk/GTK closure plus X11 libs before the
  build, which then debloats webkit2gtk-4.1 to its mini variant.
- **Tray indicator** — `libappindicator-sys` `dlopen`s
  `libayatana-appindicator3.so.1` at startup and panics without it, and a
  `dlopen`ed library is absent from the ELF `NEEDED` entries, so an `ldd` scan
  never bundles it: the app fails at startup on
  `cannot open shared object file`. `buildPackages` installs
  `libayatana-appindicator`, and
  `quickSharun.libraries` hands `/usr/lib/libayatana-appindicator3.so.1` to
  quick-sharun as a deploy target, which bundles it together with its `ldd`
  closure (`libayatana-indicator`, `libdbusmenu-{glib,gtk3}`).
- **OpenSSL 3 ABI** — the 0.8.10 payload links `libssl.so.3` and
  `libcrypto.so.3` (0.8.7 linked no OpenSSL at all). Arch's `openssl` package
  is version 4 and ships only the `.so.4` sonames, so quick-sharun aborted on
  `bin/little-genius is missing libraries` and the build failed unclassified.
  `buildPackages` installs `core/openssl-3`, which provides the version-3
  sonames, and quick-sharun bundles them from the closure.
- **Updater** — the manifest endpoint embedded once in the `little-genius` ELF
  is rewritten to a never-resolving host with a same-length patch
  (`https://update.invalid/lg/manifest.json` is byte-identical in length to the
  original). The residual scan for the endpoint runs at `severity: error`:
  there is exactly one copy and nothing legitimately keeps it.
- **Memory scanning caveat** — the `.deb` postinst grants `cap_sys_ptrace` to
  the installed binary so it can read the game's process memory. An AppImage
  cannot carry file capabilities, so that step is skipped here; the app detects
  the missing capability at runtime and falls back to its authorization-prompt
  path instead of failing.
- **Local data** — the app stores its encrypted progress under Tauri's
  `app_data_dir` for the bundle identifier `org.avakot.littlegenius`
  (`~/.local/share/org.avakot.littlegenius`), which the cask's zap removes.

## Local run

Locally, `libayatana-appindicator` must already be present or
`tapbuild build` stops with `Missing quick-sharun library`.
`PACKAGE_VERSION` is the requested version and is required; the build fails
if the resolved version differs (CI always sets it).

```sh
sudo pacman -S libayatana-appindicator
TARGET_ARCH=amd64 ./build.sh
```
