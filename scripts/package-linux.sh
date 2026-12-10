#!/usr/bin/env bash
set -euo pipefail
umask 022
export LC_ALL=C

if [[ $# -ne 2 || $1 != --no-sign || ( $2 != arm64 && $2 != amd64 ) ]]; then
    printf 'usage: bash scripts/package-linux.sh --no-sign {arm64|amd64}\n' >&2
    exit 2
fi

root=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$root"
mkdir -p build
[[ ! -L build ]]
staging=$(mktemp -d "$root/build/.markstack-linux.XXXXXX")
trap 'find "$staging" -depth -delete' EXIT
export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-0}

go tool viva package --target linux --arch "$2" --format deb --no-sign --out "$staging/stock"
packages=("$staging/stock"/*.deb)
[[ ${#packages[@]} == 1 && -f ${packages[0]} ]]
package=${packages[0]}
go run ./scripts/patch-linux-package.go "$root" "$2" "$root/build" "$package"
output="build/${package##*/}"
printf 'Unsigned Linux development package: %s\n' "$output"
