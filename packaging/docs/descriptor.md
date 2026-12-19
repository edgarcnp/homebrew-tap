# Descriptor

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
record whose `app` does not — `tapbuild report` refuses such a record first.

| Field | Meaning |
| --- | --- |
| `id`, `cask`, `assetPrefix`, `tagPrefix` | Identity. The three names above are the same string; the release tag is `<tagPrefix><version>`. |
| `appName`, `displayName`, `comment` | Release title and desktop entry `Name=`/`Comment=`. |
| `desktopId` | Launcher name, for an app whose generic name is already taken on a user's desktop — a tool whose name belongs to another program would otherwise ship an entry in its own generic name beside that program's. Names the entry at the AppDir root, its copy under `share/applications`, the entry the cask installs, and the icon. The root name is what a user ends up with: Homebrew's `app_image` artifact installs every root `*.desktop` it finds, so a root entry named after the cask token would land beside the cask's own and give the app two launchers; the pack stage fails on the disagreement. A renamed launcher also makes the cask remove the pre-rename entry (`remove ".local/share/applications/<cask>.desktop"`), which earlier casks wrote and an image packed before the rename still installs. The icon file inside the AppImage keeps the cask token, because the cask copies that name out of the published asset. Absent means the cask token; no app in the tap sets it today. |
| `sourceRepo`, `sourceOwner` | Repository the build checks out as the source checkout (`<owner>/<repo>`), and the owner of its fallback fork: when `sourceRepo` is unreachable, CI falls back to `<sourceOwner>/<repo>`. |
| `sourceDir`, `buildCommand` | Where CI `cd`s before building. `sourceDir` must be `packaging/apps/<app>`: the app id, directory, cask token and asset prefix are one name end to end; `buildCommand` must be `./build.sh`. |
| `debloatArgs` | pkgforge debloat flags. |
| `buildPackages` | Arch packages CI installs into the build container for this app, beyond the shared toolchain — for libraries that must exist at pack time, e.g. one named in `quickSharun.libraries`. |
| `architectures` | Arches this app ships; the pipeline builds, publishes and checks only these. |
| `binaryTargets` | Names the cask must expose on `PATH` (checked by `tapbuild cask --action check`). |
| `artifact` | Where the **requested version's** payload comes from: `github-release`, `json-asset`, `mozilla-release`, `update-manifest` or `avakot`; a font app takes `github-release` only. `mozilla-release` requires a `tarball-tree` payload; `update-manifest` and `avakot` require `deb-tree`/`deb-files`; a `github-release` asset template for an AppImage app must end in `.deb` (deb payload), `.AppImage` (appimage-tree) or `.tar.gz`/`.tar.xz`/`.tar.zst` (tarball-tree); a font app's template must end in `.zip` (`font-files`). The old `advisory` alias is removed. |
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
| `waylandOnly` | Boolean, `true` by default: the finished AppImage refuses to start without a Wayland session, and refuses one whose socket is not there (a name resolves against `XDG_RUNTIME_DIR`, a path stands as it is, `WAYLAND_SOCKET` needs no path) — the case a toolkit otherwise answers by drawing on Xwayland. The guard is one repo-owned hook (`internal/build/assets/wayland-only.hook`, embedded in the Go binary and installed by `tapbuild finalize` as `bin/00-wayland-only.hook`), so it is a field rather than a per-app file. An app whose runtime pins itself to X11, which cannot be talked out of it from outside the process, sets it to `false`; no app in the tap does today. |
| `waylandBackend` | Optional, one of `auto`, `gdk`, `electron` or `moz`: the toolkit switch `tapbuild finalize` appends to that guard, so the window is the toolkit's native Wayland one whatever the host environment says. `gdk` exports `GDK_BACKEND=wayland` (GTK and WebKit payloads); `moz` exports `MOZ_ENABLE_WAYLAND=1` and `GDK_BACKEND=wayland`, because Firefox with the first alone logs "fallback to X11" and starts on Xwayland when the compositor is unreachable, while the second makes GTK refuse the X11 backend; `electron` exports `XDG_SESSION_TYPE=wayland` and `ELECTRON_OZONE_PLATFORM_HINT=wayland`, because Electron 38 made `--ozone-platform=auto` the default and removed the hint variable while 20-37 only read the hint. With `WAYLAND_DISPLAY` set, a 41 build opens a Wayland connection whatever the session type says, so the first line states the session rather than deciding the backend — but a build container exports neither. `auto` exports nothing, for a toolkit that already follows `WAYLAND_DISPLAY` (GPUI's Zed and GitComet, winit's ArtCraft); `check-tools` warns when a descriptor that has not opted out declares neither, so a new app states its answer instead of inheriting silence. |
| `watch` | Optional release-watch block (`feedUrl`, `format`, `versionPattern`, optional `skipPattern`, `repo`, and `versionField` for `"json"`). `format` — `"atom"`, `"json"` or `"github-release"` — must be declared: the API's reader still defaults an absent one to atom, but this validator does not, so a forgotten format fails here instead of silently watching the wrong reader. The pattern matches the feed entry *title* and capture group 1 is the version: the atom entry title, the release `name` for `"github-release"` (falling back to `tag_name` when GitHub left the name empty), or the `versionField` value (a dotted path, e.g. `version`) for `"json"`, which reads a single version string from a JSON document for upstreams like avakot that publish no feed. A `"github-release"` feed must be the pinned `https://api.github.com/repos/<owner>/<repo>/releases/latest` URL, and so must a `"json"` watch that reads a field of the release object behind it; that reader may name only `tag_name` or `name`. Where the source is a choice, the order is the provider's own release or update API first, the git host's Atom feed second and any other feed last: the provider's API answers the version its own updater would install, and a GitHub-hosted app's releases are also published at `https://github.com/<owner>/<repo>/releases.atom`, which needs no token. An Atom title is a human string, so its pattern includes whatever the title puts around the tag (`ArtCraft Launcher v…`, `GitComet v…`) and rejects the prereleases, nightlies and staging tags the feed lists; the reader scans newest-first and takes the first entry the pattern accepts, so a rejected title falls through to the next one. The pinned `"github-release"` and `"json"`/`tag_name` spellings remain where the API's single latest release is the better source, such as a watch that must read the machine-set tag: they go through the API with its token and rate limit, and because the latest-release endpoint answers only a release that is neither a draft nor a prerelease, a `skipPattern` for those titles has nothing left to drop there. A retitled release can move a title-based watch away from the tag artifact resolution matches, so the descriptor is where that is corrected. The API reads this block for the version it dispatches; the tap never fetches it, so there is no feed-versus-artifact comparison. The order is applied when a descriptor is written, not at watch time, because one source is declared and the reader takes that single `feedUrl` rather than trying the next one. |

## Artifact kinds

The artifact is **declared**, never searched at runtime. The requested version
is the only version input: no resolver selects "the newest". The preference
order for choosing a declared artifact (`.deb` → tarball → `.AppImage`) applies
when a descriptor is written, not to a build: a `.deb` for the architecture
wins over a tarball, which wins over an upstream `.AppImage`. A `.rpm` is never
a candidate, because this pipeline cannot unpack one.

| Kind | Version and payload source |
| --- | --- |
| `github-release` | The release whose tag normalizes to the requested version, and the declared asset for the architecture. A `tagPrefix` plus `assetNameTemplate`; the template substitutes `{version}`, `{arch}` (amd64) and `{appimage_arch}` (x86_64), and an AppImage template must carry a placeholder (a font template may be fixed). The asset's `digest` and `size` are required; a missing tag, asset or digest is not-ready. A `.AppImage` asset additionally cross-checks the release's electron-builder update yml (SHA-512 + size); every other container is verified by the release's published SHA-256. |
| `json-asset` | A pinned https update document (VS Code's `linux-x64` endpoint) naming the asset URL, SHA-256 and version at `urlField`, `sha256Field` and `versionField`. The document's version must equal the requested version; a missing digest is not-ready. The payload is downloaded, verified and measured. |
| `mozilla-release` | The release tarball at `urlTemplate` plus its detached `.asc` signature at `signatureTemplate` (e.g. `{url}.asc`). The signature is verified with `gpgv` against the pinned release key (`keyPath`, `fingerprint`) before SHA-256 and size are computed from the verified bytes. A missing tarball or signature, or a failed signature, is not-ready. No `.deb`, no package repository. |
| `update-manifest` | A pinned https JSON manifest publishing the version and per-asset SHA-256/size. The manifest's version must equal the requested version; the `assetTemplate` entry (`{arch}` substituted) must carry that version as a download-path segment on a pinned host. A mismatch, a missing entry or a missing digest is not-ready. |
| `avakot` (`packaging/internal/artifact/avakot.go`) | Provider-specific manifest: avakot's `manifest.json` serves an `artifacts` map with a fixed entry name, static download URLs and no published size. The manifest and per-entry versions must equal the requested version; the payload is measured from the verified download (downloaded and discarded in `--metadata-only` mode). A missing entry or digest is not-ready. |

## Adding an app

1. `apps/<app>/app.json` — copy a similar descriptor and adjust the artifact,
   payload, icon and updater sections.
2. `apps/<app>/templates/<name>.desktop`, plus a `build.sh` shim that execs
   `${TAPBUILD_BIN:-<tap>/packaging/bin/tapbuild} build --app <app>` (copy an existing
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
build matrix and the dispatch plan read, and `tapbuild descriptor-env`, `resolve`,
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
field without the cask fails `tapbuild cask --action check`, and so does the reverse.

### Pinning and re-pinning

A font cask is re-pinned by hand: no release is published here, so nothing else
writes its version. Take the digest from the release rather than typing it —
`tapbuild resolve --metadata-only` fetches the release's own SHA-256 and size for the
requested version — then hand it to `set-version`:

```sh
packaging/scripts/setup-tapbuild.sh .
packaging/bin/tapbuild resolve --app <app> \
  --requested-version 8.0-beta.4 --output-dir /tmp/font --metadata /tmp/font/m.json \
  --metadata-only
packaging/bin/tapbuild metadata --file /tmp/font/m.json --field sha256
packaging/bin/tapbuild cask --action set-version --app <app> \
  --version 8.0-beta.4 --sha256 <digest>
```

`resolve` refuses `--arch` for a font app: the archive is the same file on every
architecture, so there is nothing to choose, and `tapbuild resolve` selects the
release marked prerelease only because the descriptor's `channel` says so. Nor
does it download the archive: `--metadata-only` reads the release's published
SHA-256 and size, which is exactly what the cask pin needs.

When the pinned family reaches stable, do the same with the stable version and
flip `channel` to `"stable"`: the caveats and the `livecheck` skip come out of
the cask in the same change. If Homebrew ships the variant itself by then, drop
the cask and point at theirs instead.
