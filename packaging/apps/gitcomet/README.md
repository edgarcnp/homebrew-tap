# gitcomet

Descriptor: [`app.json`](app.json). Shared stages and the field reference are in
the [pipeline README](../../README.md).

Built from GitComet's GitHub release `.deb`.

## Trust model

GitHub release asset: the release whose tag normalizes to the requested version
must carry `gitcomet_<version>-1_amd64.deb` with a SHA-256 `digest` and a sane
`size`; the download is verified against both. A missing tag, asset or digest is
a typed not-ready. The cask's `sha256` starts as placeholders and is filled on
the first publish, pinning the final AppImage at install.

## App-specific

- **Version source** — `github-release` with tag prefix `v` and asset template
  `gitcomet_{version}-1_{arch}.deb`, which is upstream's own package name from
  its GitHub release and its `apt.gitcomet.dev` archive alike. The watch reads
  upstream's releases Atom feed; the tap resolves only the requested release.
- **Payload** — `deb-files`: the package's `usr/bin/gitcomet` lands in
  `AppDir/bin`, and its declared `Architecture` is checked before extraction —
  the tarball this descriptor used before stated nothing for the pipeline to
  verify. The icon is the package's own
  `usr/share/icons/hicolor/512x512/apps/gitcomet.png`, so the repo-owned copy
  the icon-less tarball needed is gone; the desktop entry is still rendered from
  the template, because the package's own entry names a system path.
- **No webkit** — GitComet is a GPUI/OpenGL app, not GTK/WebKit. It links only
  base system libraries, which sharun reaches through `ldd` and bundles, so the
  host needs none of them. `debloatArgs` is `--add-common` alone — the tool's
  own usage examples show it standalone, it implies `--add-mesa` (which this
  app wants), and nothing here needs ffmpeg.
- **Updater** — upstream's check is read-only: it queries the releases API and
  shows a toast with a link, it never downloads or installs anything. Setting
  `GITCOMET_NO_UPDATE_CHECK=1` — upstream's supported switch, written to the
  AppDir `.env` by `tapbuild finalize` — disables it, so there is no endpoint to
  patch and no residual scan to assert one.
- **Release watch** — `atom` over `Auto-Explore/GitComet`'s releases feed,
  whose entry titles are `GitComet v<version>`. The pattern carries the title's
  prefix and a plain `X.Y.Z`, so upstream's `-rc.N` titles are skipped and the
  reader falls through to the newest stable entry. A retitled stable release
  moves the watched version, so the descriptor's pattern follows the title. The
  cask's livecheck reads this tap's own release tags (the versions the pipeline
  published), so it never sees an upstream rc.
- **Local data** — the app keeps its records under XDG data and state
  (`~/.local/share/gitcomet`, `~/.local/state/gitcomet`) and its history-search
  scratch files under `~/.cache/gitcomet`; upstream defines no config
  directory. The cask's zap removes all three.
