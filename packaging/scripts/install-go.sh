#!/bin/bash
set -Eeuo pipefail

# Installs the pinned Go toolchain used to build tapbuild. The version and the
# per-architecture SHA-256 digests are the single source of truth for local
# scripts, CI and the builder image; packaging/go.mod must agree with the
# version. Renovate owns the pins in this file.
#
# Usage: install-go.sh <destination>
#   destination   directory that will contain go/ (e.g. /usr/local)

GO_VERSION="1.27.5"
GO_SHA256_AMD64="174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91"
GO_SHA256_ARM64="6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb"

# Global so the EXIT trap can still see it after main returns.
tmp_dir=""

info() { printf '[INFO] %s\n' "$*" >&2; }
error()
{
  printf '[ERROR] %s\n' "$*" >&2
  exit 1
}

main()
{
  local dest="${1:-}"
  if [[ -z "${dest}" ]]
  then
    error "usage: install-go.sh <destination>"
  fi
  local repo_root
  repo_root="$(cd "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
  if [[ -f "${repo_root}/packaging/go.mod" ]]
  then
    local go_mod_version
    go_mod_version="$(awk '$1 == "go" {print $2; exit}' "${repo_root}/packaging/go.mod")"
    [[ "${go_mod_version}" == "${GO_VERSION}" ]] ||
      error "packaging/go.mod requires Go ${go_mod_version}, but install-go.sh pins ${GO_VERSION}"
  fi

  local machine go_arch sha256
  machine="$(uname -m)"
  case "${machine}" in
    x86_64 | amd64)
      go_arch="amd64"
      sha256="${GO_SHA256_AMD64}"
      ;;
    aarch64 | arm64)
      go_arch="arm64"
      sha256="${GO_SHA256_ARM64}"
      ;;
    *)
      error "unsupported architecture for Go toolchain: ${machine}"
      ;;
  esac

  if [[ -x "${dest}/go/bin/go" ]] &&
    [[ "$("${dest}/go/bin/go" env GOVERSION 2>/dev/null || true)" == "go${GO_VERSION}" ]]
  then
    info "Go ${GO_VERSION} already installed at ${dest}/go"
    return 0
  fi

  local archive
  tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/install-go.XXXXXX")"
  trap 'rm -rf -- "${tmp_dir}"' EXIT
  archive="${tmp_dir}/go${GO_VERSION}.linux-${go_arch}.tar.gz"
  info "Downloading Go ${GO_VERSION} (linux-${go_arch})"
  curl -fL --retry 5 --retry-all-errors --retry-delay 5 \
    -o "${archive}" \
    "https://go.dev/dl/go${GO_VERSION}.linux-${go_arch}.tar.gz" ||
    error "Failed to download Go ${GO_VERSION}"
  echo "${sha256}  ${archive}" | sha256sum -c - >/dev/null ||
    error "Go archive checksum mismatch"
  tar -C "${tmp_dir}" -xzf "${archive}"
  mkdir -p -- "${dest}"
  local backup=""
  if [[ -e "${dest}/go" || -L "${dest}/go" ]]
  then
    backup="${dest}/.go-backup.$$"
    rm -rf -- "${backup}"
    mv -- "${dest}/go" "${backup}"
  fi
  if ! mv -- "${tmp_dir}/go" "${dest}/go"
  then
    if [[ -n "${backup}" ]]
    then
      mv -- "${backup}" "${dest}/go" || true
    fi
    error "Failed to install Go ${GO_VERSION} at ${dest}/go"
  fi
  if [[ -n "${backup}" ]]
  then
    rm -rf -- "${backup}"
  fi
  info "Installed Go ${GO_VERSION} at ${dest}/go"
}

main "$@"
