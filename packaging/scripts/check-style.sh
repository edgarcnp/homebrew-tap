#!/bin/bash
# Local gate: runs the same checks as the CI test-bot workflow.
# Install as a pre-push hook:
#   ln -sf ../../packaging/scripts/check-style.sh .git/hooks/pre-push
# Or run manually before pushing:
#   packaging/scripts/check-style.sh

set -euo pipefail

TAP_REPO="${GITHUB_REPOSITORY:-edgarcnp/homebrew-tap}"
TAP_DIR="$(brew --repository "${TAP_REPO}")"
cd "${TAP_DIR}"

echo "=== shellcheck ==="
# globbed so a new script is covered automatically, and --enable=all turns
# on the optional checks `brew style` runs, so they fail here before they fail
# in CI
find packaging -name '*.sh' -print0 | xargs -0 shellcheck --enable=all -x -P packaging
echo "shellcheck: OK"

echo "=== Go packaging engine ==="
if ! command -v go >/dev/null 2>&1
then
  echo "[ERROR] go: not installed; install Go 1.27.5 or run packaging/scripts/setup-tapbuild.sh" >&2
  exit 1
fi
(
  cd packaging
  test -z "$(gofmt -l .)"
  go vet ./...
  go test ./...
)
echo "Go packaging engine: OK"

echo "=== packaging tools ==="
packaging/scripts/check-tools.sh
echo "packaging tools: OK"

echo "=== brew style ==="
packaging/scripts/style.sh
echo "brew style: OK"

echo "=== brew audit ==="
for cask in "${TAP_DIR}"/Casks/*.rb
do
  brew audit --cask "edgarcnp/tap/$(basename "${cask}" .rb)"
done
echo "brew audit: OK"

echo "=== actionlint ==="
if ! command -v actionlint >/dev/null 2>&1
then
  echo "[ERROR] actionlint: not installed" >&2
  exit 1
fi
# no arguments: actionlint discovers .github/workflows/*.yml itself
actionlint
echo "actionlint: OK"

echo "--- all gates passed ---"
