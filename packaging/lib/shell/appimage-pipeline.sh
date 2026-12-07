#!/bin/bash

# The AppImage build pipeline, driven by the app descriptor. Every app's
# build.sh calls these stages in order; per-app behavior lives in app.json.
#
# Globals produced here (consumed below and by the caller):
#   APP_ID APP_JSON PACKAGE_NAME LAUNCHER_NAME PACKAGE_VERSION
#   TARGET_ARCH DEB_ARCH APPIMAGE_ARCH
#   WORK_DIR DIST_DIR APPDIR METADATA_PATH PAYLOAD_PATH PAYLOAD_ROOT
#
# Requires: bash, jq, bun (the fbr CLI), and the app's own tooling (dpkg-deb,
# quick-sharun, APPIMAGETOOL).
# shellcheck disable=SC2154 # globals are provided by pipeline_init
(return 0 2>/dev/null) || exit 1

PIPELINE_LIB_DIR="$(cd "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PIPELINE_REPO_DIR="$(cd "${PIPELINE_LIB_DIR}/../../.." && pwd)"
FBR_ENTRY="${FBR_ENTRY:-${PIPELINE_REPO_DIR}/packaging/bin/fbr.ts}"

# shellcheck disable=SC1091 # sourced file is followed only when shellcheck runs with -x
# shellcheck source=lib/shell/shell-common.sh
. "${PIPELINE_LIB_DIR}/shell-common.sh"

fbr()
{
  bun "${FBR_ENTRY}" "$@"
}

descriptor_field()
{
  jq -r "$1" <<<"${APP_JSON}"
}

# A boolean, as jq's exit status rather than a printed word: `//` counts `false`
# as absent, so a printed default has already read an opt-out as a yes.
descriptor_flag()
{
  jq -e "$1" <<<"${APP_JSON}" >/dev/null
}

# Name of the desktop entry packed into the AppImage: the descriptor's
# desktopId when it sets one, else the cask token. The cask installs its own
# entry under the same name, so an app whose generic name belongs to something
# else (a name another program on the desktop already uses) does not ship a
# second "<cask>.desktop" for the app's own desktop integration to install
# beside it.
launcher_name()
{
  local name
  name="$(descriptor_field '.desktopId // .cask')"
  if [[ ! "${name}" =~ ^[a-z0-9][a-z0-9-]{0,63}$ ]]
  then
    error "unsafe desktop entry name: ${name}"
  fi
  printf '%s\n' "${name}"
}

# Loads and validates the descriptor, then resolves the build environment.
# Usage: pipeline_init <app-id>
pipeline_init()
{
  APP_ID="$1"
  REPO_DIR="${PIPELINE_REPO_DIR}"
  ensure_file_exists "${FBR_ENTRY}" "fbr CLI"
  command -v jq >/dev/null 2>&1 || error "jq is required"
  APP_JSON="$(fbr descriptor --app "${APP_ID}")"

  PACKAGE_NAME="$(descriptor_field '.cask')"
  LAUNCHER_NAME="$(launcher_name)"
  TARGET_ARCH="${TARGET_ARCH:-$(uname -m)}"

  # The one arch mapping lives in fbr arch (core/architecture.ts).
  local arch_line
  arch_line="$(fbr arch --arch "${TARGET_ARCH}")"
  DEB_ARCH="${arch_line% *}"
  APPIMAGE_ARCH="${arch_line#* }"

  if [[ -n "${WORK_DIR_OVERRIDE:-}" ]]
  then
    WORK_DIR_OVERRIDE="$(validate_absolute_override "${WORK_DIR_OVERRIDE}" "WORK_DIR_OVERRIDE")"
  fi
  setup_work_dir "${APP_ID}-build"
  if [[ -n "${DIST_DIR_OVERRIDE:-}" ]]
  then
    DIST_DIR="$(validate_absolute_override "${DIST_DIR_OVERRIDE}" "DIST_DIR_OVERRIDE")"
  else
    DIST_DIR="${REPO_DIR}/dist"
  fi
  APPDIR="$(resolve_appdir_override "${REPO_DIR}" "${DIST_DIR}")"
  [[ -z "${PACKAGE_VERSION:-}" ]] || validate_package_version "${PACKAGE_VERSION}"

  info "Building ${APP_ID} for ${DEB_ARCH} (descriptor from packaging/apps/${APP_ID}/app.json)"
}

# Resolves the upstream payload and pins PACKAGE_VERSION.
pipeline_resolve()
{
  info "Resolving ${APP_ID} for ${DEB_ARCH}"
  METADATA_PATH="${WORK_DIR}/metadata.json"
  # The requested version is the only version this build may produce: the
  # workflow passes the API's dispatched version as PACKAGE_VERSION (or
  # REQUESTED_VERSION), a local run passes PACKAGE_VERSION.
  local requested_version="${PACKAGE_VERSION:-${REQUESTED_VERSION:-}}"
  [[ -n "${requested_version}" ]] || error "PACKAGE_VERSION or REQUESTED_VERSION must name the version to resolve"
  if [[ -n "${PACKAGE_VERSION:-}" && -n "${REQUESTED_VERSION:-}" && "${PACKAGE_VERSION}" != "${REQUESTED_VERSION}" ]]
  then
    error "PACKAGE_VERSION ${PACKAGE_VERSION} != REQUESTED_VERSION ${REQUESTED_VERSION}"
  fi
  # Forward the workflow's fragment path the way pipeline_neutralize does: a
  # classified resolve failure (upstream outage, checksum mismatch, guard) must
  # name itself in the run record instead of falling back to BUILD_FAILED.
  local -a resolve_args=(resolve
    --app "${APP_ID}"
    --arch "${DEB_ARCH}"
    --requested-version "${requested_version}"
    --output-dir "${WORK_DIR}"
    --metadata "${METADATA_PATH}")
  if [[ -n "${FBR_FAILURE_OUT:-}" ]]
  then
    resolve_args+=(--failure-out "${FBR_FAILURE_OUT}")
  fi
  PAYLOAD_PATH="$(fbr "${resolve_args[@]}")"

  local resolved_version
  resolved_version="$(fbr metadata --file "${METADATA_PATH}" --field version)"
  [[ "${resolved_version}" == "${requested_version}" ]] || error "Resolved version ${resolved_version} != requested ${requested_version}"
  PACKAGE_VERSION="${resolved_version}"
  validate_package_version "${PACKAGE_VERSION}"
  info "Resolved version ${PACKAGE_VERSION}"
}

# The resolver is the only stage that needs the GitHub API token. Drop it
# before the payload is unpacked or run: extracting an upstream AppImage and
# the smoke gate execute third-party code, which must not inherit the
# credential the workflow handed to the build.
pipeline_drop_github_token()
{
  unset GH_TOKEN GITHUB_TOKEN
}

# Unpacks the payload into PAYLOAD_ROOT: dpkg-deb -x for .deb payloads, the
# AppImage's own --appimage-extract (no FUSE needed) for upstream AppImages, and
# plain tar for a bundle tarball.
pipeline_extract()
{
  local kind
  kind="$(descriptor_field '.payload.kind')"
  case "${kind}" in
    appimage-tree)
      local payload_dir="${WORK_DIR}/extracted"
      mkdir -p -- "${payload_dir}"
      chmod +x -- "${PAYLOAD_PATH}"
      (cd "${payload_dir}" && "${PAYLOAD_PATH}" --appimage-extract >/dev/null)
      PAYLOAD_ROOT="${payload_dir}/squashfs-root"
      [[ -d "${PAYLOAD_ROOT}" ]] || error "upstream AppImage extracted to no squashfs-root"
      ;;
    deb-tree | deb-files)
      local deb_payload="${WORK_DIR}/deb-payload"
      mkdir -p -- "${deb_payload}"
      local actual_arch
      actual_arch="$(dpkg-deb -f "${PAYLOAD_PATH}" Architecture)"
      [[ "${actual_arch}" == "${DEB_ARCH}" ]] || error "Package arch ${actual_arch} != requested ${DEB_ARCH}"
      dpkg-deb -x "${PAYLOAD_PATH}" "${deb_payload}"
      PAYLOAD_ROOT="${deb_payload}"
      ;;
    tarball-tree)
      # Any tarball compression: an application tarball (.tar.gz), a Mozilla
      # release tarball (.tar.xz) and ThinkRail's Electrobun bundle (.tar.zst)
      # all land here. `tar -f` detects the compression from the archive itself
      # and shells out to the matching tool, which the builder image carries.
      local tar_payload="${WORK_DIR}/tar-payload"
      mkdir -p -- "${tar_payload}"
      tar -xf "${PAYLOAD_PATH}" -C "${tar_payload}"
      PAYLOAD_ROOT="${tar_payload}"
      ;;
    *)
      error "Unknown payload kind in descriptor: ${kind}"
      ;;
  esac
}

# The directory inside a tarball payload that pipeline_stage stages. An
# explicit payload.root wins; otherwise the tarball must contain exactly one
# top-level directory (GitComet and ArtCraft name it after the version).
payload_tarball_root()
{
  local root
  root="$(descriptor_field '.payload.root // empty')"
  if [[ -n "${root}" ]]
  then
    printf '%s\n' "${root}"
    return 0
  fi
  local -a entries=()
  local entry
  while IFS= read -r -d '' entry
  do
    entries+=("${entry}")
  done < <(find "${PAYLOAD_ROOT}" -mindepth 1 -maxdepth 1 -print0)
  if [[ ${#entries[@]} -ne 1 ]] || [[ ! -d "${entries[0]:-}" ]]
  then
    error "Tarball payload must have exactly one top-level directory, or declare payload.root"
  fi
  basename -- "${entries[0]}"
}

is_excluded_payload_entry()
{
  local name="$1"
  local pattern
  while IFS= read -r pattern
  do
    [[ -n "${pattern}" ]] || continue
    # Intentional glob match: exclude entries are exact names or "*.ext" globs.
    # shellcheck disable=SC2053
    [[ "${name}" == ${pattern} ]] && return 0
  done < <(descriptor_field '.payload.exclude[]?')
  return 1
}

# A payload that names no arch (an AppImage, or a bundle tarball) carries no
# metadata to trust, so verify the bytes: every ELF in the staged directory must
# carry the requested e_machine. Non-ELF entries (launcher scripts) are skipped.
# e_machine is the little-endian u16 at offset 18; its low byte identifies
# x86-64 (62) and aarch64 (183).
assert_dir_elf_arch()
{
  local dir="$1"
  local expected
  case "${APPIMAGE_ARCH}" in
    x86_64) expected=62 ;;
    aarch64) expected=183 ;;
    *) error "No ELF machine mapping for AppImage arch ${APPIMAGE_ARCH}" ;;
  esac
  local entry magic machine
  for entry in "${dir}/"*
  do
    [[ -f "${entry}" ]] || continue
    magic="$(head -c 4 -- "${entry}" | od -An -tx1 | tr -d ' \n')"
    [[ "${magic}" == "7f454c46" ]] || continue
    machine="$(od -An -tu1 -j 18 -N 1 -- "${entry}" | tr -d ' ')"
    if [[ "${machine}" != "${expected}" ]]
    then
      classify_failure GUARD_VIOLATION "payload binary ${entry} is not ${APPIMAGE_ARCH}"
      error "Payload binary ${entry} is not ${APPIMAGE_ARCH} (ELF machine ${machine})"
    fi
  done
}

assert_bin_elf_arch()
{
  assert_dir_elf_arch "${APPDIR}/bin"
}

# Stages the payload into AppDir/bin (and AppDir/usr when the descriptor moves
# the vendored usr/ to the AppDir root; a bundle tarball is staged at the AppDir
# root instead, keeping its own bin/ libexec/ lib/ share/ layout).
pipeline_stage()
{
  local kind
  kind="$(descriptor_field '.payload.kind')"
  rm -rf -- "${APPDIR}"
  mkdir -p -- "${APPDIR}/bin" "${APPDIR}/share/applications" \
    "${APPDIR}/share/icons/hicolor/$(descriptor_field '.icon.size')/apps"

  case "${kind}" in
    deb-tree)
      local tree
      tree="$(descriptor_field '.payload.tree')"
      [[ -d "${PAYLOAD_ROOT}/${tree}" ]] || error "Missing payload tree: ${PAYLOAD_ROOT}/${tree}"
      cp -aT -- "${PAYLOAD_ROOT}/${tree}" "${APPDIR}/bin"
      ;;
    deb-files)
      local file
      while IFS= read -r file
      do
        ensure_file_exists "${PAYLOAD_ROOT}/${file}" "payload file ${file}"
        cp -a -- "${PAYLOAD_ROOT}/${file}" "${APPDIR}/bin/"
      done < <(descriptor_field '.payload.files[]')
      # A tree the app resolves outside bin/ keeps its own AppDir destination:
      # a Tauri payload reads <AppDir>/lib/<product name>/resources, and
      # staging it under bin/ would move the resources out of reach. Two reads
      # per entry, because jq -r emits one line per value and a path may hold a
      # tab (which @tsv would escape).
      local tree_source tree_target
      while IFS= read -r tree_source && IFS= read -r tree_target
      do
        [[ -d "${PAYLOAD_ROOT}/${tree_source}" ]] ||
          error "Missing payload tree: ${PAYLOAD_ROOT}/${tree_source}"
        mkdir -p -- "$(dirname -- "${APPDIR}/${tree_target}")"
        cp -aT -- "${PAYLOAD_ROOT}/${tree_source}" "${APPDIR}/${tree_target}"
      done < <(descriptor_field '.payload.trees[]? | .source, .target')
      ;;
    appimage-tree)
      # Entry by entry, renaming the scoped executable and dropping the upstream
      # AppDir furniture this pipeline replaces.
      local entry name target move_usr
      move_usr="$(descriptor_field '.payload.moveUsrToRoot // false')"
      while IFS= read -r -d '' entry
      do
        name="$(basename -- "${entry}")"
        is_excluded_payload_entry "${name}" && continue
        # usr/ is copied to the AppDir root below, not into bin/.
        [[ "${name}" == "usr" && "${move_usr}" == "true" ]] && continue
        target="$(jq -r --arg name "${name}" \
          '(.payload.rename // {})[$name] // empty' <<<"${APP_JSON}")"
        if [[ -n "${target}" ]]
        then
          cp -a -- "${entry}" "${APPDIR}/bin/${target}"
        else
          cp -a -- "${entry}" "${APPDIR}/bin/"
        fi
      done < <(find "${PAYLOAD_ROOT}" -mindepth 1 -maxdepth 1 -print0)
      if [[ "${move_usr}" == "true" ]]
      then
        cp -a -- "${PAYLOAD_ROOT}/usr" "${APPDIR}/usr"
      fi
      assert_bin_elf_arch
      ;;
    tarball-tree)
      local root target
      root="$(payload_tarball_root)"
      target="$(descriptor_field '.payload.target // "root"')"
      [[ -d "${PAYLOAD_ROOT}/${root}" ]] || error "Missing payload tree: ${PAYLOAD_ROOT}/${root}"
      local source_dir destination entry name
      source_dir="${PAYLOAD_ROOT}/${root}"
      case "${target}" in
        root)
          # A bundle keeps its own layout: bin/, libexec/, lib/ and share/ land
          # at the AppDir root, so its binaries keep resolving $ORIGIN/../lib
          # and the CLI keeps finding ../libexec/zed-editor beside itself.
          destination="${APPDIR}"
          ;;
        bin)
          # An application tarball is a flat install tree: its contents become
          # AppDir/bin, the same layout the old .deb tree produced.
          destination="${APPDIR}/bin"
          ;;
        *)
          error "Unknown tarball target in descriptor: ${target}"
          ;;
      esac
      # Entry by entry so descriptor-declared names/globs can be skipped (an
      # upstream docs tree that repeats a slug the updater scan rejects).
      while IFS= read -r -d '' entry
      do
        name="$(basename -- "${entry}")"
        is_excluded_payload_entry "${name}" && continue
        cp -a -- "${entry}" "${destination}/"
      done < <(find "${source_dir}" -mindepth 1 -maxdepth 1 -print0)
      assert_bin_elf_arch
      # The editor lives outside bin/, so nothing else would check its arch.
      if [[ -d "${APPDIR}/libexec" ]]
      then
        assert_dir_elf_arch "${APPDIR}/libexec"
      fi
      ;;
    *)
      error "Unknown payload kind in descriptor: ${kind}"
      ;;
  esac
}

# Creates the descriptor's relative symlinks in the finished AppDir. An app that
# resolves its own files beside the launcher at the extracted AppImage root
# (a self-extracting launcher looks for resources/bin/<launcher> there) needs
# the staged tree linked
# into that shape before the image is packed.
pipeline_link_appdir_entries()
{
  local link target full target_relative
  while IFS=$'\t' read -r link target
  do
    [[ -n "${link}" ]] || continue
    full="${APPDIR}/${link}"
    if [[ -e "${full}" || -L "${full}" ]]
    then
      error "AppDir link already exists: ${link}"
    fi
    [[ -e "${APPDIR}/${target}" ]] || error "Missing AppDir link target: ${target}"
    mkdir -p -- "$(dirname -- "${full}")"
    target_relative="$(realpath --relative-to="$(dirname -- "${full}")" "${APPDIR}/${target}")"
    [[ -n "${target_relative}" ]] || error "Failed to compute relative target for ${link}"
    ln -s -- "${target_relative}" "${full}"
    info "Linked ${link} -> ${target_relative}"
  done < <(descriptor_field '.appDirLinks // [] | .[] | [.link, .target] | @tsv')
}

# Neutralizes the app's own updater and fails when a declared endpoint survives.
pipeline_neutralize()
{
  # FBR_FAILURE_OUT (set by the workflow) lets a surviving updater endpoint be
  # classified as UPDATER_RESIDUAL instead of the generic build failure the
  # step would otherwise record.
  if [[ -n "${FBR_FAILURE_OUT:-}" ]]
  then
    fbr neutralize --app "${APP_ID}" --appdir "${APPDIR}" --failure-out "${FBR_FAILURE_OUT}"
  else
    fbr neutralize --app "${APP_ID}" --appdir "${APPDIR}"
  fi
}

pipeline_render_desktop()
{
  local desktop_file
  desktop_file="$(fbr render-desktop \
    --app "${APP_ID}" \
    --version "${PACKAGE_VERSION}" \
    --appdir "${APPDIR}")"
  cp -- "${desktop_file}" "${APPDIR}/share/applications/${LAUNCHER_NAME}.desktop"
}

pipeline_install_icon()
{
  local size base upstream_icon name extension root
  size="$(descriptor_field '.icon.size')"
  base="$(descriptor_field '.icon.base // "payload"')"
  if [[ "${base}" == "app" ]]
  then
    # A repo-owned icon for an upstream tarball that ships none (GitComet).
    upstream_icon="${PIPELINE_REPO_DIR}/$(descriptor_field '.sourceDir')/$(descriptor_field '.icon.source')"
  else
    upstream_icon="${PAYLOAD_ROOT}/$(descriptor_field '.icon.source')"
    if [[ ! -f "${upstream_icon}" && "$(descriptor_field '.payload.kind')" == "tarball-tree" ]]
    then
      # The icon path is relative to the payload's own tree, not the tarball's
      # wrapper directory.
      root="$(payload_tarball_root)"
      upstream_icon="${PAYLOAD_ROOT}/${root}/$(descriptor_field '.icon.source')"
    fi
  fi
  ensure_file_exists "${upstream_icon}" "upstream icon"
  # Keep the payload icon's own extension: a raster icon lands in its WxH
  # hicolor directory, an SVG in the scalable one. A dotless basename keeps
  # the historical .png name.
  name="${upstream_icon##*/}"
  extension="${name##*.}"
  if [[ "${extension}" == "${name}" ]]
  then
    extension="png"
  fi
  # The icon keeps the cask token: the cask copies "${PACKAGE_NAME}.${extension}"
  # out of the published AppImage, so renaming it here would only pair with a
  # cask that already reads the new name.
  cp -- "${upstream_icon}" "${APPDIR}/${PACKAGE_NAME}.${extension}"
  cp -- "${upstream_icon}" "${APPDIR}/share/icons/hicolor/${size}/apps/${PACKAGE_NAME}.${extension}"
}

# quick-sharun hardlinks sharun over every nested bin/ executable whose basename
# also lands in shared/bin, and over lib/ executables deployed via ADD_DIR
# (e.g. the webkit2gtk helpers in lib/webkit2gtk-4.1). sharun resolves its root
# from /proc/self/exe, so only a wrapper directly under bin/ resolves without
# the environment; a nested one (e.g. an Electron app spawning
# bin/resources/<name>) or a lib/ copy fails at runtime once the environment is
# cleared. This stage re-points each such wrapper at the working bin/<name>
# wrapper with a relative symlink (which sharun follows), then asserts the
# whole AppDir: the only sharun hardlinks left are sharun itself and the
# bin/<name> wrappers. Helpers the app runs outside the mount never reach this
# stage: pipeline_restore_host_helpers already put their pristine binaries back
# (see hostHelpers in the README).
pipeline_reconcile_sharun_sidecars()
{
  local sharun sidecar relative name wrapper real target reconciled
  sharun="${APPDIR}/sharun"
  [[ -x "${sharun}" ]] || return 0
  command -v realpath >/dev/null 2>&1 || error "realpath is required"

  reconciled=0
  while IFS= read -r -d '' sidecar
  do
    # every hardlink of sharun (a real sidecar binary is a distinct inode)
    if [[ "${sidecar}" == "${sharun}" ]]
    then
      continue
    fi
    relative="${sidecar#"${APPDIR}/"}"
    name="${sidecar##*/}"
    # a wrapper directly under bin/ is the one slot sharun resolves
    if [[ "${sidecar%/*}" == "${APPDIR}/bin" ]]
    then
      continue
    fi
    wrapper="${APPDIR}/bin/${name}"
    real="${APPDIR}/shared/bin/${name}"
    if [[ -f "${wrapper}" ]] && [[ "${wrapper}" -ef "${sharun}" ]] && [[ -x "${real}" ]]
    then
      target="$(realpath --relative-to="${sidecar%/*}" "${wrapper}")"
      [[ -n "${target}" ]] || error "Failed to compute relative target for ${relative}"
      ln -sfn "${target}" "${sidecar}"
      reconciled=$((reconciled + 1))
      info "Relinked ${relative} -> ${target}"
      continue
    fi
    if [[ "${sidecar}" == "${APPDIR}/bin/"* ]]
    then
      error "Nested sharun wrapper ${relative} has no bin/${name} wrapper for shared/bin/${name}; it would fail at runtime"
    fi
    error "sharun hardlink outside the legal slots (${relative}); only bin/<name> resolves shared/bin/${name}"
  done < <(find "${APPDIR}" -xdev -type f -samefile "${sharun}" -print0)
  [[ "${reconciled}" -eq 0 ]] || info "Reconciled ${reconciled} nested sharun sidecar(s)"
}

# A declared runtime target is a file the payload spawns by its own path (a
# bundled Node, for instance). quick-sharun deploys it to shared/bin/<name>
# with a bin/<name> wrapper, but it only hardlinks sharun over executables
# under bin/, so the declared path keeps the pristine host-linked copy: the app
# would run that one while the bundled copy goes unreached, and the image
# would carry the binary twice. Point the declared path at its wrapper, the one
# slot sharun resolves without the environment, so the app runs the
# bundled-loader copy.
pipeline_link_runtime_targets()
{
  local sharun target destination name wrapper real relative
  sharun="${APPDIR}/sharun"
  [[ -x "${sharun}" ]] || return 0
  while IFS= read -r target
  do
    [[ -n "${target}" ]] || continue
    destination="${APPDIR}/${target}"
    name="${target##*/}"
    wrapper="${APPDIR}/bin/${name}"
    real="${APPDIR}/shared/bin/${name}"
    if [[ ! -f "${wrapper}" ]] || [[ ! "${wrapper}" -ef "${sharun}" ]]
    then
      error "Runtime target ${target} has no sharun wrapper at bin/${name}"
    fi
    [[ -x "${real}" ]] || error "Runtime target ${target} was not deployed to shared/bin/${name}"
    relative="$(realpath --relative-to="$(dirname -- "${destination}")" "${wrapper}")"
    if [[ -L "${destination}" ]] && [[ "$(readlink -- "${destination}")" == "${relative}" ]]
    then
      continue
    fi
    rm -f -- "${destination}"
    ln -s -- "${relative}" "${destination}"
    info "Linked runtime target ${target} -> ${relative}"
  done < <(descriptor_field '.quickSharun.targets // [] | .[]')
}

# A bundle tarball's CLI re-execs a sibling binary by relative path (Zed's
# `zed` runs ../libexec/zed-editor). That exec goes through the host's
# ld-linux while the binary's rpath pulls the AppImage's bundled libc, so on a
# host whose glibc is older than the bundled one the child dies on a
# GLIBC_PRIVATE symbol before it can open a window and its parent waits on it
# forever: the processes stay, the window never appears (Zed 1.27.0 on host
# glibc 2.43 against bundled 2.44: __pointer_chk_guard). quick-sharun already
# deployed the same binary behind the bundled loader as shared/bin/<name> with
# a bin/<name> wrapper, so the pristine copy becomes a shim that runs that
# wrapper. The shim re-exports APPDIR and SHARUN_DIR: a caller started from
# inside another AppImage leaves both pointing at its own mount, and sharun
# would then resolve shared/bin/<name> in that mount instead.
pipeline_shim_bundle_libexec()
{
  local sharun bundle_binary name marker shim
  marker='generated by the fbr pipeline: runs the bundled-loader wrapper'
  sharun="${APPDIR}/sharun"
  [[ -x "${sharun}" ]] || return 0

  for bundle_binary in "${APPDIR}/libexec/"*
  do
    [[ -f "${bundle_binary}" ]] || continue
    name="${bundle_binary##*/}"
    # Only a binary quick-sharun deployed behind a bin/ wrapper can be
    # re-pointed; anything else keeps the layout its bundle expects.
    if [[ ! "${APPDIR}/bin/${name}" -ef "${sharun}" ]]
    then
      continue
    fi
    [[ "${name}" =~ ^[A-Za-z0-9._+-]+$ ]] || error "Refusing unsafe libexec binary name: ${name}"
    [[ -x "${APPDIR}/shared/bin/${name}" ]] || error "Missing shared/bin/${name} for libexec/${name}"
    # a resumed or re-run stage must stay clean
    if grep -qF -- "${marker}" "${bundle_binary}" 2>/dev/null
    then
      continue
    fi
    shim="${bundle_binary}.shim"
    cat >"${shim}" <<EOF
#!/bin/sh
# ${marker}
set -e
appdir=\$(cd -- "\$(dirname -- "\$0")/.." && pwd)
APPDIR="\${appdir}"
SHARUN_DIR="\${appdir}"
export APPDIR SHARUN_DIR
exec "\${appdir}/bin/${name}" "\$@"
EOF
    chmod 0755 "${shim}"
    mv -f -- "${shim}" "${bundle_binary}"
    info "Shimmed libexec/${name} to run bin/${name} under the bundled loader"
  done
}

# quick-sharun reads its knobs from the environment; export the descriptor's so
# CI and a local build.sh apply the same configuration.
pipeline_export_quick_sharun_env()
{
  local hooks key value line
  hooks="$(descriptor_field '.quickSharun.hooks // [] | join(":")')"
  if [[ -n "${hooks}" ]]
  then
    export ADD_HOOKS="${ADD_HOOKS:+${ADD_HOOKS}:}${hooks}"
    info "quick-sharun ADD_HOOKS=${ADD_HOOKS}"
  fi
  while IFS= read -r line
  do
    [[ -n "${line}" ]] || continue
    key="${line%%=*}"
    value="${line#*=}"
    export "${key}=${value}"
    info "quick-sharun ${key}=${value}"
  done < <(descriptor_field '.quickSharun.env // {} | to_entries[] | "\(.key)=\(.value)"')
}

# Helpers the app runs outside the mount (the descriptor's hostHelpers, AppDir
# paths under bin/) must stay host-runnable, so stash pristine copies before
# quick-sharun runs: its Electron scan adds every deployable binary under
# bin/resources and _handle_nested_bins hardlinks sharun over nested
# executables, and the app copies the helper out at runtime — e.g.
# opencode-desktop staging bin/resources/opencode-cli to userData — where a
# sharun wrapper dies with "Interpreter not found!".
pipeline_stash_host_helpers()
{
  local stash_dir helper source
  stash_dir="${WORK_DIR}/host-helpers"
  while IFS= read -r helper
  do
    [[ -n "${helper}" ]] || continue
    source="${APPDIR}/${helper}"
    ensure_file_exists "${source}" "host helper ${helper}"
    mkdir -p -- "${stash_dir}/$(dirname -- "${helper}")"
    cp -a -- "${source}" "${stash_dir}/${helper}"
    # Remember whether a top-level wrapper for this basename already exists:
    # only an auto-created one may be removed again at restore time.
    if [[ ! -e "${APPDIR}/bin/$(basename -- "${helper}")" ]]
    then
      printf '%s\n' "$(basename -- "${helper}")" >>"${stash_dir}/.auto-tops"
    fi
  done < <(descriptor_field '.hostHelpers // [] | .[]')
}

# Restores the stashed host helpers over whatever quick-sharun left behind
# (a nested sharun hardlink) and drops the auto-created top-level wrapper plus
# its shared/bin duplicate, leaving the pristine upstream binary as the single
# copy. Runs before the sidecar reconciliation, which then has nothing to
# repair for these paths.
pipeline_restore_host_helpers()
{
  local stash_dir helper dest name top real
  stash_dir="${WORK_DIR}/host-helpers"
  [[ -d "${stash_dir}" ]] || return 0
  while IFS= read -r helper
  do
    [[ -n "${helper}" ]] || continue
    dest="${APPDIR}/${helper}"
    [[ -f "${stash_dir}/${helper}" ]] || error "Missing stashed host helper: ${helper}"
    # rm first: cp would follow the reconcile symlink onto the top wrapper.
    rm -f -- "${dest}"
    cp -a -- "${stash_dir}/${helper}" "${dest}"
    chmod 0755 -- "${dest}"
    [[ -x "${dest}" ]] || error "Restored host helper is not executable: ${helper}"
    if [[ -e "${APPDIR}/sharun" ]] && [[ "${dest}" -ef "${APPDIR}/sharun" ]]
    then
      error "Restored host helper is still a sharun wrapper: ${helper}"
    fi
    name="$(basename -- "${helper}")"
    top="${APPDIR}/bin/${name}"
    real="${APPDIR}/shared/bin/${name}"
    if [[ -f "${stash_dir}/.auto-tops" ]] && grep -Fxq -- "${name}" "${stash_dir}/.auto-tops"
    then
      if [[ -e "${top}" ]]
      then
        if [[ "${top}" -ef "${APPDIR}/sharun" ]]
        then
          rm -f -- "${top}"
          info "Removed auto-created sharun wrapper bin/${name}"
        else
          error "Refusing to remove non-sharun top-level file bin/${name}"
        fi
      fi
      if [[ -e "${real}" ]]
      then
        rm -f -- "${real}"
        info "Removed sharun duplicate shared/bin/${name}"
      fi
    fi
  done < <(descriptor_field '.hostHelpers // [] | .[]')
}

# Fills TARGETS with the quick-sharun deploy targets: the staged payload
# binaries, every runtime executable the descriptor declares outside bin/
# (a bundled Node, which the payload spawns but does not expose on PATH), and
# every library the descriptor declares for a runtime dlopen. quick-sharun
# bundles a library only when it is a target or reachable from one, and an app
# that dlopens a library never links it, so ldd would never surface it.
pipeline_collect_targets()
{
  TARGETS=()
  if [[ "$(descriptor_field '.payload.kind')" == "deb-files" ]]
  then
    local file
    while IFS= read -r file
    do
      TARGETS+=("${APPDIR}/bin/$(basename -- "${file}")")
    done < <(descriptor_field '.payload.files[]')
  else
    # Electron payloads: quick-sharun auto-detects the electron binary from the
    # staged tree and deploys its support libraries.
    local -a staged=("${APPDIR}/bin/"*)
    if [[ ${#staged[@]} -eq 0 || ! -e ${staged[0]} ]]
    then
      error "No staged binaries in ${APPDIR}/bin"
    fi
    TARGETS=("${staged[@]}")
    # A bundle tarball keeps its main executable outside bin/ (Zed's editor is
    # libexec/zed-editor), so those are targets too: quick-sharun bundles a
    # library only when a target reaches it, and the editor is what dlopens
    # Vulkan and the GL stack.
    if [[ "$(descriptor_field '.payload.kind')" == "tarball-tree" ]]
    then
      local bundle_binary
      for bundle_binary in "${APPDIR}/libexec/"*
      do
        if [[ -f "${bundle_binary}" ]]
        then
          TARGETS+=("${bundle_binary}")
        fi
      done
    fi
  fi

  local library
  while IFS= read -r library
  do
    [[ -e "${library}" ]] || error "Missing quick-sharun library: ${library}"
    TARGETS+=("${library}")
  done < <(descriptor_field '.quickSharun.libraries // [] | .[]')

  local target
  while IFS= read -r target
  do
    [[ -n "${target}" ]] || continue
    [[ -e "${APPDIR}/${target}" ]] || error "Missing quick-sharun target: ${APPDIR}/${target}"
    TARGETS+=("${APPDIR}/${target}")
  done < <(descriptor_field '.quickSharun.targets // [] | .[]')
}

# Names the abort quick-sharun reports when a staged binary needs a soname the
# build environment does not carry. The fragment lists the sonames its scan
# could not resolve, which is the whole diagnostic; the workflow's generic
# BUILD_FAILED told the reader nothing. Anything it cannot attribute stays
# unclassified, so the record's fallback is still the only guess in play.
classify_quick_sharun_failure()
{
  local log="$1"
  [[ -f "${log}" ]] || return 1
  grep -q 'is missing libraries' "${log}" || return 1

  local missing
  missing="$(grep -oE '[^[:space:]]+ => not found' "${log}" | awk '{print $1}' | sort -u | tr '\n' ' ')"
  missing="${missing% }"
  if [[ -n "${missing}" ]]
  then
    classify_failure MISSING_PAYLOAD_LIB "payload libraries missing from the build environment: ${missing}"
  else
    classify_failure MISSING_PAYLOAD_LIB "payload libraries missing from the build environment"
  fi
}

# Runs quick-sharun with its output kept. The log is what names a missing-library
# abort, and it stays in the work dir for the run; a failure it cannot attribute
# aborts without a classification, exactly as before.
pipeline_run_quick_sharun()
{
  local log="${WORK_DIR}/quick-sharun.log"
  # A staged tree can keep its libraries beside its binaries (Firefox's deb tree
  # does, and those libraries carry no $ORIGIN rpath), so the staged bin dir must
  # be on the search path for quick-sharun's ldd and strace scans to resolve
  # siblings; without it the build aborts on "missing libraries". Scoped to the
  # call so the later appimagetool run sees the ambient env.
  local search_path="${APPDIR}/bin${LD_LIBRARY_PATH:+:${LD_LIBRARY_PATH}}"
  if LD_LIBRARY_PATH="${search_path}" quick-sharun "${TARGETS[@]}" 2>&1 | tee "${log}"
  then
    return 0
  fi
  classify_quick_sharun_failure "${log}" || true
  error "quick-sharun failed"
}

# Basenames of the desktop entries at the root of an extracted AppImage,
# sorted. Homebrew's app_image artifact installs exactly these, so this is what
# a user's applications directory receives from the install.
desktop_entry_names()
{
  local appdir_root="$1"
  [[ -d "${appdir_root}" ]] || return 0
  find -L "${appdir_root}" -maxdepth 1 -type f -name '*.desktop' -printf '%f\n' | LC_ALL=C sort
}

# Fails unless the packed AppImage's root carries the entry the cask installs,
# and nothing else. The artifact installs every root "*.desktop" it finds, so
# an entry under another name lands beside the cask's own postflight entry and
# the app gets two launchers (one under the cask token, one renamed).
pipeline_assert_packaged_desktop()
{
  local appimage="$1" extract_dir expected names
  expected="${LAUNCHER_NAME}.desktop"
  extract_dir="$(mktemp -d "${TMPDIR:-/tmp}/fbr-desktop.XXXXXX")" || error "mktemp failed for the desktop entry check"
  # The runtime extracts the image root into squashfs-root, the directory
  # Homebrew's app_image artifact globs for "*.desktop".
  if ! (cd "${extract_dir}" && "${appimage}" --appimage-extract '*.desktop' >/dev/null 2>&1)
  then
    rm -rf -- "${extract_dir}"
    error "Desktop entry check: --appimage-extract failed for ${appimage}"
  fi
  names="$(desktop_entry_names "${extract_dir}/squashfs-root")"
  rm -rf -- "${extract_dir}"
  if [[ "${names}" != "${expected}" ]]
  then
    error "the packaged AppImage ships '${names:-no desktop entry}' at its root; expected only ${expected}, because Homebrew's app_image artifact installs the root entry beside the cask's own"
  fi
}

# Packages the AppDir: quick-sharun (AppRun + the runtime closure including
# libc), then the pkgforge appimagetool via APPIMAGETOOL, then the smoke gate.
pipeline_pack()
{
  normalize_package_payload_permissions "${APPDIR}"

  export APPDIR
  export OUTPATH="${DIST_DIR}"
  export OUTNAME="${PACKAGE_NAME}-${PACKAGE_VERSION}-${APPIMAGE_ARCH}.AppImage"
  export ARCH="${APPIMAGE_ARCH}"
  export VERSION="${PACKAGE_VERSION}"
  mkdir -p -- "${DIST_DIR}"

  command -v quick-sharun >/dev/null 2>&1 || error "quick-sharun is required.
Install the Anylinux tools (packaging/scripts/install-anylinux-tools.sh) or add it to PATH."
  [[ -n "${APPIMAGETOOL:-}" && -x "${APPIMAGETOOL}" ]] || error "APPIMAGETOOL is not executable: ${APPIMAGETOOL:-<unset>}"

  pipeline_collect_targets
  pipeline_export_quick_sharun_env
  pipeline_stash_host_helpers
  pipeline_run_quick_sharun
  pipeline_restore_host_helpers
  pipeline_reconcile_sharun_sidecars
  pipeline_link_runtime_targets
  pipeline_shim_bundle_libexec

  # .env and the runtime hook belong to the finished AppDir (after AppRun exists).
  fbr finalize --app "${APP_ID}" --appdir "${APPDIR}"

  # Links last, so a descriptor that names a file quick-sharun or finalize
  # already wrote fails here instead of writing through the symlink.
  pipeline_link_appdir_entries

  if ! "${APPIMAGETOOL}"
  then
    error "appimagetool failed"
  fi

  local output_file="${DIST_DIR}/${OUTNAME}"
  if [[ ! -f "${output_file}" ]]
  then
    # The earliest site that knows the artifact is missing; the workflow's
    # post-build check is the backstop for a build command that exits 0.
    classify_failure ARTIFACT_MISSING "the build produced no AppImage at ${output_file}"
    error "Missing AppImage output: ${output_file}"
  fi
  chmod 0755 -- "${output_file}"
  # Before the smoke gate: a wrong root entry is a structural defect that a
  # successful launch says nothing about.
  pipeline_assert_packaged_desktop "${output_file}"
  # Chromium bundles need --no-sandbox to start headless. Any other toolkit
  # rejects it as an unknown flag and exits 2 before launching anything, which
  # would let the gate pass without ever starting the app (Zed). The flag follows
  # the toolkit the descriptor already names for the Wayland switch, not the
  # payload container: a Chromium AppDir is Chromium however its tree was
  # staged, and a native one is native with or without dpkg.
  local -a smoke_launch_args=()
  if [[ "$(descriptor_field '.waylandBackend // "auto"')" == "electron" ]]
  then
    smoke_launch_args=(--no-sandbox)
  fi
  # The gate gives the app the display it declares: Wayland-only apps get the
  # hook's own contract (a headless weston socket), and an app whose runtime
  # pins itself to X11 gets an Xvfb display instead of failing on a compositor
  # it never asked for.
  local smoke_display=wayland
  if descriptor_flag '.waylandOnly == false'
  then
    smoke_display=xvfb
  fi
  SMOKE_DISPLAY="${smoke_display}" \
    SMOKE_IGNORE_DEFUNCT="$(descriptor_field '.smoke.ignoreDefunct // [] | join(" ")')" \
    smoke_test_appimage "${output_file}" "${smoke_launch_args[@]}"
  info "Built AppImage: ${output_file}"
}
