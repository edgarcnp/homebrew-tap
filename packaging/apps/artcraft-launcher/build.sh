#!/bin/bash
set -Eeuo pipefail

# Thin shim: run the Go pipeline. Per-app configuration lives in app.json.
repo_root="$(cd "$(dirname -- "${BASH_SOURCE[0]:-$0}")/../../.." && pwd)"
tapbuild="${TAPBUILD_BIN:-${repo_root}/packaging/bin/tapbuild}"
if [[ ! -x "${tapbuild}" ]]
then
  echo "tapbuild binary not found at ${tapbuild}; run packaging/scripts/setup-tapbuild.sh" >&2
  exit 1
fi
exec "${tapbuild}" build --app artcraft-launcher
