#!/bin/bash
set -Eeuo pipefail

# Thin shim: run the Go pipeline. Per-app configuration lives in app.json.
repo_root="$(cd "$(dirname -- "${BASH_SOURCE[0]:-$0}")/../../.." && pwd)"
fbr="${FBR_BIN:-${repo_root}/packaging/bin/fbr}"
if [[ ! -x "${fbr}" ]]
then
  echo "fbr binary not found at ${fbr}; run packaging/scripts/setup-fbr.sh" >&2
  exit 1
fi
exec "${fbr}" build --app artcraft-launcher
