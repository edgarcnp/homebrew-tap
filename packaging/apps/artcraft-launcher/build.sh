#!/bin/bash
set -Eeuo pipefail

# Thin shim: route to the Go pipeline when FBR_BIN names the binary; otherwise
# run the legacy shell pipeline. Per-app configuration lives in app.json.
if [[ -n "${FBR_BIN:-}" ]]
then
  exec "${FBR_BIN}" build --app artcraft-launcher
fi
# shellcheck source=lib/shell/build-appimage.sh
exec "$(cd "$(dirname -- "${BASH_SOURCE[0]:-$0}")/../../lib/shell" && pwd)/build-appimage.sh" artcraft-launcher
