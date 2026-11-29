# edgarcnp/tap

A Homebrew tap of Linux desktop apps with FUSE3 support, repackaged as AppImages,
plus one font cask installed straight from its upstream release.

> [!WARNING]
> This is a personal tap, not an official distribution channel for any of the
> apps it lists. Each cask is packaged on a best-effort basis for my own use
> and published in case it is useful to someone else, so casks may be added,
> changed, or dropped at any time and without notice — including a change of
> version, contents, or availability that upstream does not make. Nothing here
> carries a support commitment or a promise of continuity. The apps themselves
> belong to their respective projects, which are not affiliated with this tap
> and do not endorse these builds.

> [!CAUTION]
> The app casks are Wayland only: without a Wayland session these builds exit
> instead of opening a window. The font cask installs files and is unaffected.

## Install

Install an app by its full cask name:

```sh
brew install --cask edgarcnp/tap/<cask>
```

Or add the tap once and then install by the short name:

```sh
brew tap edgarcnp/tap
brew install --cask <cask>
```

## Casks

### Apps

| Cask | App | Notes |
| --- | --- | --- |
| `artcraft-launcher` | [ArtCraft Launcher](https://github.com/storytold/craft-launcher) | |
| `firefox` | [Firefox](https://www.mozilla.org/firefox/) | en-US build; [hardware decoding notes](packaging/apps/firefox/README.md) |
| `gitcomet` | [GitComet](https://gitcomet.dev/) | |
| `little-genius` | [Little Genius](https://lg.avakot.org/) | |
| `opencode-desktop` | [OpenCode Desktop](https://opencode.ai/) | |
| `thinkrail` | [ThinkRail](https://github.com/JetBrains/thinkrail) | stable channel only; X11 only, since Electrobun forces it |
| `vscode` | [Visual Studio Code](https://code.visualstudio.com/) | |
| `wfhelper` | [WFHelper](https://github.com/WFHelper/WFHelper) | |
| `zed` | [Zed](https://zed.dev/) | stable channel only |

> [!NOTE]
> Every app here is amd64-only. On an arm64 machine, `brew install --cask`
> stops right away instead of downloading a build it cannot run.

### Fonts

| Cask | Font | Notes |
| --- | --- | --- |
| `font-maple-mono-normal-nl-nf-mono` | [Maple Mono](https://font.subf.dev/) | NFMono variant with ligatures off; pinned to the upstream 8.0 beta, to move to the stable channel once 8.0 ships |

A font file is the same on every architecture, so a font cask installs anywhere
and carries no `depends_on arch`.

## How these AppImages differ

These apps are still normal AppImages: one self-contained file per app, with
nothing to install by hand. A few things are different from most AppImages
you may have used:
- **They bring their own basic libraries.** Most AppImages rely on the C
  library and other basics already installed on your computer, and they can
  refuse to start on older or less common systems, saying a library is
  missing or too old. These pack those libraries inside, so they start where
  a classic build would not.
- **FUSE is optional.** Most AppImages need FUSE3 to mount themselves like a
  small disk. These use FUSE3 when your system has it, and quietly unpack
  into a temporary folder and run from there when it does not. Either way,
  there is nothing for you to set up.
- **They never update themselves.** There is no built-in updater and nothing
  runs in the background. Homebrew pins each version, so
  `brew upgrade --cask <cask>` is how updates happen.
- **The download carries more than the app.** The app files are compressed
  with a newer format (DWARFS), but the file also includes the libraries the
  app needs, so it can be larger than a classic AppImage of the same app. A
  classic build expects your computer to provide those libraries instead.
- **Sandboxing may need a one-time OK.** Browsers and other sandboxed apps
  use a Linux feature called unprivileged user namespaces. Most distributions
  allow it. A few, among them Ubuntu 24.04 and newer and secureblue, restrict
  it, and on those systems the first launch explains the situation and offers
  to lift the restriction for you.

The apps themselves are the same official releases the projects publish. Only
the packaging around them is different.

The font cask is not an AppImage and none of the above applies to it: it
installs font files into your local font directory (`~/.local/share/fonts`
unless `HOMEBREW_XDG_DATA_HOME` says otherwise), and Homebrew removes them on
uninstall.

## Requirements

- Linux with Homebrew. Fedora is the best-supported system here, Atomic flavor
  included, though the apps run on other distributions too.
- A Wayland desktop, for the app casks. Every one refuses to start without a
  Wayland session and asks its toolkit for a native Wayland window; `thinkrail`
  is the one that runs on X11, because the runtime it ships chooses it. The font
  cask needs no desktop at all.

## What a cask installs

- The AppImage, in `~/Applications`. You can put it somewhere else with
  `brew install --cask --appimagedir=<dir>`.
- A launcher on your `PATH`, so you can start the app from a terminal, plus a
  menu entry and icon under `~/.local/share/`.

The font cask installs the family's files into the font directory above and
nothing else.

## Uninstall

```sh
brew uninstall --cask <cask>
```

Add `--zap` to remove the desktop entry and icon along with the app. If the
app is already gone, add `--force` as well:

```sh
brew uninstall --cask --zap <cask>
```

## Documentation

For how these builds are made, see
[`packaging/README.md`](packaging/README.md). The short version: they are the
upstream releases, packed with pkgforge's `appimagetool` (uruntime and DWARFS,
where a classic AppImage uses AppImageKit and squashfs).

## License

Apache-2.0. See [LICENSE](LICENSE).
