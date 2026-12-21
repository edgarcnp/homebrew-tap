# Builder image for the AppImage pipeline: the Arch base toolchain every build
# job used to install on each run, baked once and shared by every app. Built by
# .github/workflows/builder.yml and pinned by tag+digest in
# packaging/builder/pins.json.
#
# One base image serves every app. Pack-time libraries an app needs but the
# base does not carry (little-genius's webkit2gtk/GTK closure, for example) are
# declared in the descriptor's buildPackages and installed by the build job
# before the pack stages, so there is no image variant to select.
#
# The package list is deliberately small. This pipeline repackages released
# binaries and never compiles app payloads, so build systems (the base-devel
# meta: gcc, autoconf, automake, gettext, groff, texinfo, ...) stay out; the GUI libraries
# a payload links against come from get-debloated-pkgs at build time, as they
# always have. What is here:
#   - binutils: quick-sharun's strip pass (skipped, with a warning, when absent)
#   - file: the magic database quick-sharun can bundle
#   - nss: Electron's libnss3 must exist in the build environment for the
#     closure scan to find it
#   - weston: the smoke gate runs every AppImage on its headless backend, since
#     the builds are Wayland-only and Xvfb is an X11 display
#   - xorg-server-xvfb: the same gate gives an app that opted out of the Wayland
#     rule (waylandOnly: false) an X11 display instead
#   - the rest is download, extract, verify and packing tooling, plus the Go
#     toolchain that builds the tapbuild CLI from the tap checkout.
#
# Renovate owns the pins: the FROM digest (docker manager), the appimagetool
# version in the URL below (regex manager), the Go version/checksums in
# packaging/scripts/install-go.sh (regex manager), and
# packaging/scripts/install-anylinux-tools.sh (git-refs manager).
#
# Build from the repository root:
#   docker build -f packaging/builder/Dockerfile .

# The base is deliberately pkgforge's archlinux image, not the official
# archlinux one: quick-sharun and get-debloated-pkgs are developed against it,
# the per-run builds used it before this image existed, and every AppImage
# bundles its glibc and friends. Renovate owns the digest; do not swap the base
# for a "minimal" image without re-validating the pkgforge tools against it.
FROM ghcr.io/pkgforge-dev/archlinux:v2026.12.21@sha256:ec0063ce8f9f4500e11c72267db95780cbae3ddfb75cb2645bfa742c67549f81

RUN pacman-key --init \
 && pacman -Syy --noconfirm archlinux-keyring \
 && pacman -Syu --noconfirm \
      binutils \
      curl \
      dpkg \
      file \
      git \
      gnupg \
      jq \
      nss \
      patchelf \
      unzip \
      weston \
      wget \
      xorg-server-xvfb \
      zsync \
 && pacman -Scc --noconfirm

# quick-sharun and get-debloated-pkgs, pinned to the commit the script carries.
COPY packaging/scripts/install-anylinux-tools.sh /usr/local/src/install-anylinux-tools.sh
RUN bash /usr/local/src/install-anylinux-tools.sh \
 && rm /usr/local/src/install-anylinux-tools.sh

# pkgforge appimagetool (uruntime). Renovate rewrites the version in this URL.
RUN curl -fL -o /usr/local/bin/appimagetool \
      "https://github.com/pkgforge-dev/appimagetool/releases/download/0.7.1/appimagetool-x86_64-linux" \
 && chmod 0755 /usr/local/bin/appimagetool

# Go, the CLI's build toolchain. install-go.sh holds the pinned version and
# SHA-256 digests and verifies the download; the same script runs on CI runners.
COPY packaging/go.mod /tmp/tapbuild-build/packaging/go.mod
COPY packaging/scripts/install-go.sh /tmp/tapbuild-build/packaging/scripts/install-go.sh
RUN bash /tmp/tapbuild-build/packaging/scripts/install-go.sh /usr/local \
 && ln -sf /usr/local/go/bin/go /usr/local/bin/go \
 && ln -sf /usr/local/go/bin/gofmt /usr/local/bin/gofmt \
 && rm -rf /tmp/tapbuild-build \
 && go version
