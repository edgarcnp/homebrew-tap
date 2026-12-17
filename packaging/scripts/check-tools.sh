#!/bin/bash
# Fast packaging-tool check: no AppImage build. It loads every descriptor,
# exercises the CI projection of every buildable app and the JSON Schema
# command, and checks every cask. Main pushes and the local gate run this; the
# full app build smoke is manual.

set -euo pipefail

cd "$(dirname -- "${BASH_SOURCE[0]}")/../.."

fbr="${FBR_BIN:-}"
if [[ -z "${fbr}" ]]
then
  if command -v fbr >/dev/null 2>&1
  then
    fbr="fbr"
  else
    bash packaging/scripts/setup-fbr.sh .
    fbr="packaging/bin/fbr"
  fi
fi

"${fbr}" check --all
echo "packaging tools: OK"
