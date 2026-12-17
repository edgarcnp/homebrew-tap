#!/bin/bash
set -Eeuo pipefail

# Builds the Go tapbuild binary at packaging/bin/tapbuild for the repository at
# <repo-dir>. Uses the repository's Go version from packaging/go.mod; when no
# matching toolchain is on PATH it downloads the pinned one through
# install-go.sh. Workflows call this from the setup-packaging action.
#
# Usage: setup-tapbuild.sh [repo-dir]

main()
{
  local repo_dir="${1:-}"
  if [[ -z "${repo_dir}" ]]
  then
    repo_dir="$(cd "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
  fi
  repo_dir="$(cd "${repo_dir}" && pwd)"
  local go_mod="${repo_dir}/packaging/go.mod"
  [[ -f "${go_mod}" ]] || {
    printf '[ERROR] no packaging/go.mod under %s\n' "${repo_dir}" >&2
    exit 1
  }
  local go_version
  go_version="$(awk '$1 == "go" {print $2; exit}' "${go_mod}")"

  local go_bin="${GO_BIN:-}"
  if [[ -z "${go_bin}" ]] && command -v go >/dev/null 2>&1
  then
    go_bin="$(command -v go)"
  fi
  if [[ -z "${go_bin}" ]] ||
    [[ "$("${go_bin}" env GOVERSION 2>/dev/null || true)" != "go${go_version}" ]]
  then
    local toolchain_root="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/tapbuild-go-${go_version}"
    bash "${repo_dir}/packaging/scripts/install-go.sh" "${toolchain_root}"
    go_bin="${toolchain_root}/go/bin/go"
  fi

  mkdir -p -- "${repo_dir}/packaging/bin"
  (
    cd "${repo_dir}/packaging"
    CGO_ENABLED=0 GOFLAGS=-mod=readonly "${go_bin}" build -trimpath \
      -o "${repo_dir}/packaging/bin/tapbuild" ./cmd/tapbuild
  )
  printf '[INFO] built %s\n' "${repo_dir}/packaging/bin/tapbuild" >&2
}

main "$@"
