#!/bin/bash
set -Eeuo pipefail

# Holds the builder image about to be pinned to the commit this workflow is
# running for: the OCI labels must name that commit, the version tag and this
# repository, and the sha-<short> tag must resolve to the same digest as the
# pinned version tag. It only reads the registry, so a failure leaves
# packaging/builder/pins.json untouched.
#
# Usage: verify-builder-image.sh <pinned-ref> <sha-tag-ref> <commit> <source-url>
#   pinned-ref   ghcr.io/<owner>/fbr-builder-base:<version>@sha256:<64 hex>
#   sha-tag-ref  ghcr.io/<owner>/fbr-builder-base:sha-<short>
#   commit       full git commit the image must have been built from
#   source-url   repository URL the image must declare
#
# DOCKER overrides the engine binary (the tests point it at a stub).

info() { printf '[INFO] %s\n' "$*" >&2; }
error()
{
  printf '[ERROR] %s\n' "$*" >&2
  exit 1
}

docker_()
{
  "${DOCKER:-docker}" "$@"
}

field()
{
  local format="$1" ref="$2"
  docker_ inspect --format "${format}" "${ref}"
}

main()
{
  local pinned="${1:-}" sha_ref="${2:-}" commit="${3:-}" source="${4:-}"
  if [[ -z "${pinned}" ]] || [[ -z "${sha_ref}" ]] || [[ -z "${commit}" ]] || [[ -z "${source}" ]]
  then
    error "usage: verify-builder-image.sh <pinned-ref> <sha-tag-ref> <commit> <source-url>"
  fi

  local name version digest
  [[ "${pinned}" =~ ^(.+):([^:@]+)@sha256:([0-9a-f]{64})$ ]] ||
    error "not a pinned image reference: ${pinned}"
  name="${BASH_REMATCH[1]}"
  version="${BASH_REMATCH[2]}"
  digest="sha256:${BASH_REMATCH[3]}"
  [[ "${sha_ref}" == "${name}:sha-"* ]] ||
    error "sha tag does not belong to ${name}: ${sha_ref}"

  docker_ pull "${pinned}" >/dev/null

  local revision image_version image_source
  revision="$(field '{{index .Config.Labels "org.opencontainers.image.revision"}}' "${pinned}")"
  image_version="$(field '{{index .Config.Labels "org.opencontainers.image.version"}}' "${pinned}")"
  image_source="$(field '{{index .Config.Labels "org.opencontainers.image.source"}}' "${pinned}")"
  [[ "${revision}" == "${commit}" ]] ||
    error "${pinned} was built from ${revision}, not ${commit}"
  [[ "${image_version}" == "${version}" ]] ||
    error "${pinned} declares version ${image_version}, and this tag is ${version}"
  [[ "${image_source}" == "${source}" ]] ||
    error "${pinned} declares source ${image_source}, not ${source}"

  docker_ pull "${sha_ref}" >/dev/null
  local sha_digest
  sha_digest="$(field '{{index .RepoDigests 0}}' "${sha_ref}")"
  [[ "${sha_digest}" == "${name}@${digest}" ]] ||
    error "${sha_ref} resolves to ${sha_digest}, not ${name}@${digest}"

  info "${pinned} is ${commit}'s image; ${sha_ref} names the same digest"
}

main "$@"
