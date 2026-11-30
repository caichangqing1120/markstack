#!/usr/bin/env bash
set -euo pipefail

source "$(dirname -- "$0")/release-tag.sh"
if [[ $# != 4 || ! $1 =~ ^(darwin|windows|linux)$ || ! $2 =~ ^(amd64|arm64)$ ]] || ! markstack_parse_release_tag "$3"; then
    printf 'usage: bash scripts/build-release-package.sh OS ARCH vVERSION|beta-vVERSION OUTPUT\n' >&2
    exit 2
fi
target=$1 arch=$2 version=$MARKSTACK_RELEASE_VERSION channel=$MARKSTACK_RELEASE_CHANNEL
[[ ${MARKSTACK_UPDATE_PUBLIC_KEY:-} =~ ^[A-Za-z0-9+/]{43}=$ ]]
if [[ $channel == beta ]]; then
    [[ ${MARKSTACK_UPDATE_FEED_URL:-} =~ ^https://[A-Za-z0-9./_-]+/releases/download/beta/latest\.json$ ]]
else
    [[ ${MARKSTACK_UPDATE_FEED_URL:-} =~ ^https://[A-Za-z0-9./_-]+/releases/latest/download/latest\.json$ ]]
fi
feed_base=${MARKSTACK_UPDATE_FEED_URL%/releases/*}
stable_feed_url=$feed_base/releases/latest/download/latest.json
beta_feed_url=$feed_base/releases/download/beta/latest.json

mkdir -p -- "$4"
out=$(cd -- "$4" && pwd -P)
root=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$root"
commit=$(git rev-parse HEAD)
scratch=$(mktemp -d "${TMPDIR:-/tmp}/markstack-package.XXXXXX")
trap 'rm -rf -- "$scratch"' EXIT
mkdir -p "$scratch/assets"
cp assets/markstack-icon.png "$scratch/assets/"
awk -v version="$version" '
    /^\[app\]$/ { app=1; print; printf "version = \"%s\"\n", version; next }
    /^\[/ { app=0 }
    app && /^[[:space:]]*version[[:space:]]*=/ { next }
    { print }
' viva.toml > "$scratch/viva.toml"

flags="-s -w -buildid= -X markstack/internal/buildinfo.Version=$version -X markstack/internal/buildinfo.Commit=$commit -X markstack/internal/buildinfo.Channel=$channel -X markstack/internal/buildinfo.FeedURL=$MARKSTACK_UPDATE_FEED_URL -X markstack/internal/buildinfo.BetaFeedURL=$beta_feed_url -X markstack/internal/buildinfo.StableFeedURL=$stable_feed_url -X markstack/internal/buildinfo.PublicKey=$MARKSTACK_UPDATE_PUBLIC_KEY"
program="$scratch/markstack"
cgo=0
if [[ $target == darwin ]]; then
    cgo=1
    export CGO_CFLAGS=-mmacosx-version-min=12.0 CGO_LDFLAGS=-mmacosx-version-min=12.0
elif [[ $target == windows ]]; then
    program+=.exe
    flags+=' -H=windowsgui'
fi
GOOS="$target" GOARCH="$arch" CGO_ENABLED="$cgo" go build -trimpath -ldflags "$flags" -o "$program" ./cmd/markstack

package=(go tool viva package -C "$scratch" --target "$target" --arch "$arch" --program "$program")
case $target in
    darwin)
        signing=(--notarize)
        if [[ $channel == beta ]]; then
            signing=(--sign-identity -)
        elif [[ ${MARKSTACK_UNSIGNED_DEVELOPMENT:-} == 1 ]]; then
            signing=(--no-sign)
        fi
        "${package[@]}" --format zip --out "$out/MarkStack.app" "${signing[@]}"
        ;;
    windows)
        windows_signing=()
        if [[ $channel == beta ]]; then windows_signing=(--no-sign); fi
        go tool viva sign --target windows --program "$program" "${windows_signing[@]}"
        "${package[@]}" --format nsis,zip --out "$out" \
            --file "$root/internal/exportpdf/font/OFL.txt=PDF-Font-OFL.txt" \
            --file "$root/assets/lucide/LICENSE=Lucide-LICENSE.txt" "${windows_signing[@]}"
        ;;
    linux)
        "${package[@]}" --format tar.gz,deb --out "$out" --no-sign
        ;;
esac
