#!/bin/bash

# Shared bash primitives for the build scripts: logging, work-dir handling,
# path guards, permission normalization and the post-build smoke test. Sourced
# by appimage-pipeline.sh.
# shellcheck disable=SC2154 # globals are provided by the sourcing script
(return 0 2>/dev/null) || exit 1

info()
{
  printf '[INFO] %s\n' "$*" >&2
}

# Callers run under `set -Eeuo pipefail`; `set -E` makes this exit visible to
# the caller's ERR trap.
error()
{
  printf '[ERROR] %s\n' "$*" >&2
  exit 1
}

# Sets WORK_DIR (global) from WORK_DIR_OVERRIDE or a fresh temp dir; installs
# a cleanup trap unless the caller owns the dir via WORK_DIR_OVERRIDE.
setup_work_dir()
{
  local prefix="$1"
  WORK_DIR="${WORK_DIR_OVERRIDE:-$(mktemp -d "${TMPDIR:-/tmp}/${prefix}.XXXXXX")}" || error "mktemp failed"
  if [[ -z "${WORK_DIR_OVERRIDE:-}" ]]
  then
    # An explicit WORK_DIR_OVERRIDE is caller-owned and left alone.
    trap 'rm -rf -- "${WORK_DIR}"' EXIT
  fi
}

# Validates and normalizes an absolute, non-root override path
# (WORK_DIR_OVERRIDE and DIST_DIR_OVERRIDE style), echoing the normalized path
# so `..` cannot dodge the guards.
validate_absolute_override()
{
  local value="$1"
  local label="$2"
  [[ "${value}" == /* ]] || error "${label} must be absolute: ${value}"
  local normalized
  normalized="$(realpath -m -- "${value}")" || error "cannot normalize ${label}: ${value}"
  [[ "${normalized}" != "/" ]] || error "refusing ${label}=/"
  printf '%s\n' "${normalized}"
}

# Resolves APPDIR from APPIMAGE_APPDIR_OVERRIDE or the default inside DIST_DIR.
# Both must be inside DIST_DIR once normalized, so an override cannot point the
# stage's rm -rf at a path reached through `..`.
resolve_appdir_override()
{
  local repo_dir="$1"
  local dist_dir="$2"
  local override="${APPIMAGE_APPDIR_OVERRIDE:-}"
  local normalized_dist
  normalized_dist="$(realpath -m -- "${dist_dir}")" || error "cannot normalize DIST_DIR: ${dist_dir}"
  if [[ -n "${override}" ]]
  then
    [[ "${override}" == /* ]] || error "APPIMAGE_APPDIR_OVERRIDE must be absolute: ${override}"
    override="$(realpath -m -- "${override}")" || error "cannot normalize APPIMAGE_APPDIR_OVERRIDE: ${override}"
    [[ "${override}" == "${normalized_dist}/"* ]] || error "APPIMAGE_APPDIR_OVERRIDE must be inside DIST_DIR: ${override}"
    [[ "${override}" != "${normalized_dist}" ]] || error "refusing to operate on suspicious APPIMAGE_APPDIR_OVERRIDE"
    printf '%s\n' "${override}"
    return 0
  fi
  local default="${normalized_dist}/appimage.AppDir"
  [[ "${default}" != "${repo_dir}" && "${default}" != "${normalized_dist}" ]] || error "refusing to operate on suspicious APPDIR"
  printf '%s\n' "${default}"
}

validate_package_version()
{
  local version="${1:-}"
  [[ -n "${version}" ]] || error "PACKAGE_VERSION is empty"
  [[ "${version}" != *[/\\]* ]] || error "PACKAGE_VERSION contains path separator"
}

ensure_file_exists()
{
  local path="$1"
  local label="$2"
  [[ -f "${path}" ]] || error "Missing ${label}: ${path}"
}

# Writes the machine-readable failure fragment the build workflow uploads with
# its run record (FBR_FAILURE_OUT, set by the workflow). A no-op outside CI, so
# a local build keeps failing loudly without inventing a record. The message is
# flattened and stripped of quotes/backslashes so the fragment stays one JSON
# line; callers pass ASCII messages without them anyway.
classify_failure()
{
  local code="$1"
  local message="$2"
  [[ -n "${FBR_FAILURE_OUT:-}" ]] || return 0
  local flat
  flat="$(printf '%s' "${message}" | tr -d '\r\\"' | tr '\n' ' ')"
  printf '{"code":"%s","message":"%s"}\n' "${code}" "${flat}" >"${FBR_FAILURE_OUT}"
}

normalize_package_payload_permissions()
{
  local root="$1"

  [[ -d "${root}" ]] || error "Missing package root: ${root}"
  # Requires GNU find for -perm /... semantics.
  find "${root}" -type d -exec chmod 0755 {} +
  find "${root}" -type f \( -perm /u=x -o -perm /g=x -o -perm /o=x \) -exec chmod 0755 {} +
  find "${root}" -type f ! \( -perm /u=x -o -perm /g=x -o -perm /o=x \) -exec chmod 0644 {} +
}

# True while <pid> is a live process; a zombie has already exited.
smoke_process_running()
{
  local stat_file="/proc/$1/stat"
  local line
  [[ -r "${stat_file}" ]] || return 1
  IFS= read -r line <"${stat_file}" 2>/dev/null || return 1
  [[ "${line##*) }" != Z* ]]
}

# Zombies among <root>'s descendants, one pid per line. Read from /proc so the
# gate needs no procps in the builder image.
smoke_defunct_descendants()
{
  local root="$1"
  local -A parent_of=() state_of=()
  local stat_file line pid rest candidate node depth
  for stat_file in /proc/[0-9]*/stat
  do
    [[ -r "${stat_file}" ]] || continue
    IFS= read -r line <"${stat_file}" 2>/dev/null || continue
    pid="${line%% *}"
    [[ "${pid}" =~ ^[0-9]+$ ]] || continue
    # the state and parent fields follow "<pid> (<comm>) "
    rest="${line##*) }"
    state_of["${pid}"]="${rest%% *}"
    rest="${rest#* }"
    parent_of["${pid}"]="${rest%% *}"
  done
  for candidate in "${!state_of[@]}"
  do
    [[ "${state_of[${candidate}]}" == "Z" ]] || continue
    node="${parent_of[${candidate}]:-}"
    depth=0
    while [[ -n "${node}" && "${node}" != "0" && "${depth}" -lt 128 ]]
    do
      if [[ "${node}" == "${root}" ]]
      then
        printf '%s\n' "${candidate}"
        break
      fi
      node="${parent_of[${node}]:-}"
      depth=$((depth + 1))
    done
  done
}

# True when a defunct pid's command name is a declared, known upstream leak
# (the descriptor's smoke.ignoreDefunct, space-separated in
# SMOKE_IGNORE_DEFUNCT). Names are validated as shell-safe words by the
# descriptor loader, so word splitting here is the list itself.
smoke_defunct_ignored()
{
  local pid="$1" name candidate
  [[ -n "${SMOKE_IGNORE_DEFUNCT:-}" ]] || return 1
  name="$(cat -- "/proc/${pid}/comm" 2>/dev/null)" || return 1
  for candidate in ${SMOKE_IGNORE_DEFUNCT}
  do
    [[ "${name}" == "${candidate}" ]] && return 0
  done
  return 1
}

# The AppImages are Wayland-only, so the smoke window needs a Wayland
# compositor: weston's headless backend renders through pixman, needs no GPU or
# seat, and is what the build container carries. The caller reads
# SMOKE_WAYLAND_DISPLAY; the runtime directory, the pid and the caller's EXIT
# trap are this function's own.
smoke_start_compositor()
{
  command -v weston >/dev/null 2>&1 || {
    classify_failure GUARD_VIOLATION "smoke test: weston is missing"
    error "The smoke test needs weston.
Install it on the host, or build with the image from packaging/builder/Dockerfile."
  }
  SMOKE_RUNTIME_DIR="$(mktemp -d "${TMPDIR:-/tmp}/fbr-smoke-wayland.XXXXXX")" || error "mktemp failed for the smoke compositor"
  # An absolute socket path, so the app keeps the session's own XDG_RUNTIME_DIR:
  # replacing it would also hide the pipewire, portal and dbus sockets a real
  # launch has, and the gate would then judge an environment no user has.
  # weston still takes a plain name, resolved inside its private directory.
  SMOKE_WAYLAND_SOCKET="wayland-fbr-smoke"
  SMOKE_WAYLAND_DISPLAY="${SMOKE_RUNTIME_DIR}/${SMOKE_WAYLAND_SOCKET}"
  # `--no-config` so a weston.ini on the host cannot choose another backend or
  # socket for a gate that must behave the same way everywhere.
  XDG_RUNTIME_DIR="${SMOKE_RUNTIME_DIR}" weston \
    --no-config \
    --backend=headless-backend.so \
    --socket="${SMOKE_WAYLAND_SOCKET}" \
    --width=1280 --height=800 --idle-time=0 \
    >"${SMOKE_RUNTIME_DIR}/weston.log" 2>&1 &
  SMOKE_COMPOSITOR_PID=$!
  # The pipeline already owns an EXIT trap; this one is restored rather than
  # replaced, and it covers the paths between start and the deliberate stop: an
  # interrupt, or an `error` added to the window later.
  SMOKE_EXIT_TRAP="$(trap -p EXIT)"
  trap 'smoke_stop_compositor' EXIT
  local attempt=0
  while ((attempt < 150))
  do
    [[ -S "${SMOKE_WAYLAND_DISPLAY}" ]] && return 0
    smoke_process_running "${SMOKE_COMPOSITOR_PID}" || break
    sleep 0.2
    attempt=$((attempt + 1))
  done
  cat -- "${SMOKE_RUNTIME_DIR}/weston.log" >&2 || true
  smoke_stop_compositor
  classify_failure GUARD_VIOLATION "smoke test: weston exposed no Wayland socket"
  error "weston did not expose a Wayland socket for the smoke test"
}

# Stops the compositor, removes the runtime directory it owned and puts the
# caller's EXIT trap back.
smoke_stop_compositor()
{
  local pid="${SMOKE_COMPOSITOR_PID:-}"
  # Nothing was started (an app that draws on X11), so there is no trap of ours
  # to take back either.
  if [[ -z "${pid}" && -z "${SMOKE_RUNTIME_DIR:-}" ]]
  then
    return 0
  fi
  if [[ -n "${pid}" ]]
  then
    kill "${pid}" 2>/dev/null || true
    wait "${pid}" 2>/dev/null || true
  fi
  if [[ -n "${SMOKE_RUNTIME_DIR:-}" ]]
  then
    rm -rf -- "${SMOKE_RUNTIME_DIR}"
  fi
  SMOKE_COMPOSITOR_PID=""
  SMOKE_RUNTIME_DIR=""
  local previous="${SMOKE_EXIT_TRAP:-}"
  SMOKE_EXIT_TRAP=""
  if [[ -n "${previous}" ]]
  then
    # shellcheck disable=SC2294  # trap -p prints an installable command; running it is the only way back
    eval "${previous}"
  else
    trap - EXIT
  fi
}

# Runs the built AppImage headless and fails on dynamic-loader errors and on a
# launcher that never gets past its own dead child, mirroring quick-sharun
# --simple-test. Extra arguments are passed to the app itself (an Electron
# payload needs --no-sandbox headless). APPIMAGE_EXTRACT_AND_RUN=1 avoids a
# FUSE dependency; SMOKE_TIMEOUT (default 20s) sets the kill timeout.
#
# The child check covers the case where a repackaged app leaves the build
# looking healthy while nothing opens: the app's CLI spawns the real binary,
# that binary dies at startup, and the CLI waits on the corpse — the processes
# stay for the whole window and the loader message goes to the dead child's
# stderr, so no captured output tells the story (Zed 1.27.0 on a host glibc
# older than the bundled one). A child that exits on the way up is normal, so
# a pid has to stay defunct for SMOKE_DEFUNCT_SECONDS (default 3) first. A
# process name the descriptor declares in smoke.ignoreDefunct (passed here as
# SMOKE_IGNORE_DEFUNCT) is skipped: a known upstream leak that does not block
# the app, never a launcher stuck on its dead child.
smoke_test_appimage()
{
  local appimage="$1"
  shift
  local -a launch_args=("$@")
  local output_file output

  if [[ ! -f "${appimage}" ]]
  then
    classify_failure ARTIFACT_MISSING "smoke test: missing AppImage"
    error "Smoke test: missing AppImage: ${appimage}"
  fi
  if [[ ! -x "${appimage}" ]]
  then
    classify_failure ARTIFACT_MISSING "smoke test: AppImage is not executable"
    error "Smoke test: AppImage is not executable: ${appimage}"
  fi

  [[ "${SMOKE_TIMEOUT:-20}" =~ ^[0-9]+$ ]] || SMOKE_TIMEOUT=20
  local timeout_seconds="${SMOKE_TIMEOUT:-20}"
  [[ "${SMOKE_DEFUNCT_SECONDS:-3}" =~ ^[0-9]+$ ]] || SMOKE_DEFUNCT_SECONDS=3
  local defunct_seconds="${SMOKE_DEFUNCT_SECONDS:-3}"

  info "Smoke testing: ${appimage}"
  output_file="$(mktemp "${TMPDIR:-/tmp}/fbr-smoke.XXXXXX")" || error "mktemp failed for the smoke output"
  # An app that opts out of the Wayland rule draws on X11 and is given an X11
  # display, so the gate keeps starting it instead of watching it refuse.
  local -a runner=()
  case "${SMOKE_DISPLAY:-wayland}" in
    wayland)
      smoke_start_compositor
      # Only the compositor is pointed at the private directory: the app keeps
      # the session's XDG_RUNTIME_DIR and is told the socket by absolute path.
      runner=(env "WAYLAND_DISPLAY=${SMOKE_WAYLAND_DISPLAY}")
      ;;
    xvfb)
      command -v xvfb-run >/dev/null 2>&1 || error "The smoke test needs xvfb-run for an X11-only app."
      runner=(xvfb-run -a)
      ;;
    *)
      error "SMOKE_DISPLAY must be wayland or xvfb: ${SMOKE_DISPLAY}"
      ;;
  esac
  # In the background so the tree can be watched while it runs; the timeout
  # still bounds the whole window.
  APPIMAGE_EXTRACT_AND_RUN=1 "${runner[@]}" timeout -k 5 "${timeout_seconds}" \
    "${appimage}" "${launch_args[@]}" >"${output_file}" 2>&1 &
  local runner_pid=$!

  local -A first_seen=()
  local elapsed=0 stuck="" pid since
  while [[ -z "${stuck}" ]] && smoke_process_running "${runner_pid}"
  do
    sleep 1
    elapsed=$((elapsed + 1))
    for pid in $(smoke_defunct_descendants "${runner_pid}")
    do
      smoke_defunct_ignored "${pid}" && continue
      first_seen["${pid}"]="${first_seen[${pid}]:-${elapsed}}"
      since="${first_seen[${pid}]}"
      if ((elapsed - since >= defunct_seconds))
      then
        stuck="${pid}"
        break
      fi
    done
  done
  # A stuck child is a verdict already: stop the window instead of waiting out
  # the timeout, so the build fails on the finding rather than on the clock.
  if [[ -n "${stuck}" ]]
  then
    kill "${runner_pid}" 2>/dev/null || true
  fi
  wait "${runner_pid}" 2>/dev/null || true
  smoke_stop_compositor

  output="$(cat -- "${output_file}" 2>/dev/null || true)"
  rm -f -- "${output_file}"

  if [[ -n "${stuck}" ]]
  then
    # The launcher is waiting on a child that already exited, so the window
    # this gate exists to see never opened, and a re-run cannot fix it.
    classify_failure SMOKE_FAILED "smoke test: unreaped child"
    error "$(printf 'Smoke test failed: %s kept pid %s defunct for %ss or more, so its parent is waiting on a process that already exited\n%s' \
      "${appimage}" "${stuck}" "${defunct_seconds}" "${output}")"
  fi

  if grep -Eq 'symbol lookup error|undefined symbol|error while loading shared libraries|cannot open shared object|Cannot mount AppImage|AppRun not found|Failed to execute dwarfsextract' <<<"${output}"
  then
    # The artifact is broken, not the runner: permanent, so the record must not
    # invite a re-run of the same build.
    classify_failure SMOKE_FAILED "smoke test: loader errors"
    error "$(printf 'Smoke test failed: loader errors in %s\n%s' "${appimage}" "${output}")"
  fi
  info "Smoke test passed: ${appimage}"
}
