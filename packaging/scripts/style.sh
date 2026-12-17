#!/bin/bash
# Homebrew's style checks over the repository's authored files.

set -euo pipefail

cd "$(dirname -- "${BASH_SOURCE[0]}")/../.."

mapfile -t casks < <(find Casks -maxdepth 1 -type f -name '*.rb' | sort)
mapfile -t fixtures < <(find packaging -type f -name '*.rb' | sort)
mapfile -t shells < <(find packaging -type f -name '*.sh' | sort)
mapfile -t workflows < <(find .github/workflows -maxdepth 1 -type f -name '*.yml' | sort)

brew style "${casks[@]}" "${fixtures[@]}" "${shells[@]}" "${workflows[@]}"
