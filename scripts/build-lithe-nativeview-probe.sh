#!/usr/bin/env bash
set -euo pipefail

if [[ $# -gt 1 ]]; then
    printf 'usage: bash scripts/build-lithe-nativeview-probe.sh [output-dir]\n' >&2
    exit 2
fi

root=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
output_dir=${1:-"$root/build/lithe-nativeview-probe"}
mkdir -p "$output_dir"
cd "$root"

case "$(go env GOOS)" in
    darwin) suffix=dylib ;;
    windows) suffix=dll ;;
    *) suffix=so ;;
esac
artifact="$output_dir/markstack-nativeview-probe-$(go env GOOS)-$(go env GOARCH).$suffix"
go build -buildmode=c-shared -o "$artifact" ./cmd/lithe-nativeview-probe

symbols=$(nm -gU "$artifact" 2>/dev/null || nm -g "$artifact" 2>/dev/null || true)
if ! grep -Eq '(^|[[:space:]])_?markstack_native_probe_v0([[:space:]]|$)' <<<"$symbols"; then
    printf 'probe export missing from %s\n' "$artifact" >&2
    exit 1
fi
printf '%s\n' "$artifact"
