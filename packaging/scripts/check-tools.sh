#!/bin/bash
# Fast packaging-tool check: no AppImage build. It loads every descriptor,
# exercises the CI projection of every buildable app and the JSON Schema
# command, and checks every cask. Main pushes and the local gate run this; the
# full app build smoke is manual.

set -euo pipefail

cd "$(dirname -- "${BASH_SOURCE[0]}")/../.."

tapbuild="${TAPBUILD_BIN:-}"
if [[ -z "${tapbuild}" ]]
then
  bash packaging/scripts/setup-tapbuild.sh .
  tapbuild="packaging/bin/tapbuild"
fi

"${tapbuild}" check --all
echo "packaging tools: OK"
