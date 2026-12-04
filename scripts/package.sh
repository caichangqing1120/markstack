#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 || "$1" != "--no-sign" ]]; then
    printf 'usage: bash scripts/package.sh --no-sign\n' >&2
    exit 2
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
go tool viva package --no-sign
bash "$root/scripts/patch-macos-bundle.sh" "$root/build/MarkStack.app" "$root"
