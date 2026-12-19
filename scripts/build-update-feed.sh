#!/usr/bin/env bash
set -euo pipefail

source "$(dirname -- "$0")/release-tag.sh"
if [[ $# -lt 3 ]] || ! markstack_parse_release_tag "$1"; then
    printf 'usage: bash scripts/build-update-feed.sh vVERSION|beta-vVERSION DIST HTTPS_ASSET_BASE [os/arch=version=archive ...]\n' >&2
    exit 2
fi
version=$MARKSTACK_RELEASE_VERSION channel=$MARKSTACK_RELEASE_CHANNEL
dist=$(cd -- "$2" && pwd -P)
base_url=$3
shift 3
: "${VIVA_UPDATE_KEY:?set VIVA_UPDATE_KEY to the Viva Ed25519 private key}"
: "${MARKSTACK_UPDATE_PUBLIC_KEY:?set MARKSTACK_UPDATE_PUBLIC_KEY to the pinned public key}"
cd -- "$(dirname -- "$0")/.."

patches=()
for previous in "$@"; do patches+=(--patch-from "$previous"); done
[[ ! -e "$dist/latest.json" && ! -e "$dist/latest.json.sig" && ! -e "$dist/SHA256SUMS" ]]
shopt -s nullglob
stale=("$dist"/*.patch)
[[ ${#stale[@]} == 0 ]]
if [[ -n "${MARKSTACK_RELEASE_NOTES_FILE:-}" && -f "$MARKSTACK_RELEASE_NOTES_FILE" ]]; then
    cp -- "$MARKSTACK_RELEASE_NOTES_FILE" "$dist/release-notes.md"
elif [[ ! -f "$dist/release-notes.md" ]]; then
    if [[ -f CHANGELOG.md ]]; then
        awk -v ver="v$version" '
            $0 == "## " ver { found=1; next }
            found && /^## v[0-9]/ { exit }
            found { print }
        ' CHANGELOG.md > "$dist/release-notes.md"
    fi
    if [[ ! -s "$dist/release-notes.md" ]]; then
        {
            printf '## MarkStack v%s\n\n' "$version"
            git log -n 12 --no-merges --pretty=format:'- %s' HEAD
            printf '\n'
        } > "$dist/release-notes.md"
    fi
fi
go tool viva feed --version "$version" --channel "$channel" --dir "$dist" --base-url "$base_url" \
    --notes "$base_url/release-notes.md" --valid-for 8760h --patch-max-ratio 0.6 ${patches[@]+"${patches[@]}"}
go run ./scripts/verify-update-feed.go "$dist/latest.json" "$dist/latest.json.sig"

{
	cat THIRD-PARTY-NOTICES.txt
	printf '\nMarkverse translation references\n\n'
	cat internal/i18n/LICENSE.markverse
    printf 'Noto Sans SC Regular (PDF export)\n\n'
    cat internal/bundledfont/font/OFL.txt
    printf '\nJetBrains Mono (code font)\n\n'
    cat assets/fonts/OFL.txt
    printf '\nOpen Sans\n\n'
    cat assets/fonts/OpenSans-OFL.txt
    printf '\nLucide icons\n\n'
    cat assets/lucide/LICENSE
    printf '\nMarkverse functional icons\n\n'
    cat assets/markverse-icons/LICENSE
    printf '\nMedia dependency versions\n\n'
    cat assets/third-party/NOTICE
    for media_license in LICENSE.oksvg LICENSE.rasterx LICENSE.x-image LICENSE.math-outlines; do
        printf '\n%s\n\n' "$media_license"
        cat "assets/third-party/$media_license"
    done
} > "$dist/THIRD-PARTY-NOTICES.txt"

cd -- "$dist"
shasum -a 256 ./*.zip ./*.dmg ./*.exe ./*.tar.gz ./*.deb ./*.patch latest.json latest.json.sig release-notes.md THIRD-PARTY-NOTICES.txt > SHA256SUMS
shasum -a 256 -c SHA256SUMS
