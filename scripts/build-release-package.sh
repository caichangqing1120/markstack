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
sign_keychain=""
prior_keychains=()
macos_signing_identity=""
macos_signing_keychain_args=()
cleanup() {
    if [[ -n "$sign_keychain" ]]; then
        if [[ ${#prior_keychains[@]} -gt 0 ]]; then
            security list-keychains -d user -s "${prior_keychains[@]}" >/dev/null 2>&1 || true
        fi
        security delete-keychain "$sign_keychain" >/dev/null 2>&1 || true
    fi
    rm -rf -- "$scratch"
}
trap cleanup EXIT

sign_and_notarize_macos_app() {
    local app_path=$1
    if [[ $channel == beta || ( -z ${APPLE_SIGNING_IDENTITY:-} && -z ${APPLE_CERTIFICATE:-} ) ]]; then
        codesign --force --deep --timestamp=none --options runtime --sign - "$app_path"
        codesign --verify --strict --deep "$app_path"
        return 0
    fi
    if [[ ${MARKSTACK_UNSIGNED_DEVELOPMENT:-} == 1 ]]; then
        return 0
    fi

    local identity=${APPLE_SIGNING_IDENTITY:-}
    local keychain_arg=()
    if [[ -n ${APPLE_CERTIFICATE:-} ]]; then
        local cert_file="$scratch/certificate.p12"
        sign_keychain="$scratch/signing.keychain-db"
        local pass
        pass=$(LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32)
        printf '%s' "$APPLE_CERTIFICATE" | base64 --decode > "$cert_file"
        security create-keychain -p "$pass" "$sign_keychain"
        security set-keychain-settings -lut 3600 "$sign_keychain"
        security unlock-keychain -p "$pass" "$sign_keychain"
        security import "$cert_file" -k "$sign_keychain" -P "${APPLE_CERTIFICATE_PASSWORD:-}" -T /usr/bin/codesign -T /usr/bin/security
        security set-key-partition-list -S "apple-tool:,apple:,codesign:" -s -k "$pass" "$sign_keychain"
        rm -f -- "$cert_file"
        while IFS= read -r line; do
            line=${line#"${line%%[![:space:]]*}"}
            line=${line%"${line##*[![:space:]]}"}
            if [[ $line == \"*\" ]]; then
                prior_keychains+=("${line:1:${#line}-2}")
            fi
        done < <(security list-keychains -d user)
        if [[ ${#prior_keychains[@]} -gt 0 ]]; then
            security list-keychains -d user -s "$sign_keychain" "${prior_keychains[@]}"
        else
            security list-keychains -d user -s "$sign_keychain"
        fi
        if [[ -z $identity ]]; then
            identity=$(security find-identity -v -p codesigning "$sign_keychain" | sed -nE 's/^[[:space:]]*[0-9]+\)[[:space:]]+([0-9A-Fa-f]{40})[[:space:]]+".*/\1/p' | head -n1)
        fi
        keychain_arg=(--keychain "$sign_keychain")
    fi
    if [[ -z $identity ]]; then
        printf 'missing APPLE_SIGNING_IDENTITY for stable macOS signing\n' >&2
        return 1
    fi

    codesign --force --timestamp --options runtime ${keychain_arg[@]+"${keychain_arg[@]}"} --sign "$identity" "$app_path"
    codesign --verify --strict --deep "$app_path"
    macos_signing_identity=$identity
    macos_signing_keychain_args=(${keychain_arg[@]+"${keychain_arg[@]}"})
    notarize_macos_artifact "$app_path"
}

notarize_macos_artifact() {
    local artifact_path=$1 submit_path=$1

    local notary_args=()
    if [[ -n ${APPLE_NOTARY_PROFILE:-} ]]; then
        notary_args=(--keychain-profile "$APPLE_NOTARY_PROFILE")
    elif [[ -n ${APPLE_API_KEY:-} && -n ${APPLE_API_KEY_ID:-} && -n ${APPLE_API_ISSUER:-} ]]; then
        notary_args=(--key "$APPLE_API_KEY" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER")
    elif [[ -n ${APPLE_ID:-} && -n ${APPLE_PASSWORD:-} && -n ${APPLE_TEAM_ID:-} ]]; then
        notary_args=(--apple-id "$APPLE_ID" --password "$APPLE_PASSWORD" --team-id "$APPLE_TEAM_ID")
    else
        printf 'missing Apple notarization credentials for stable macOS release\n' >&2
        return 1
    fi

    if [[ -d $artifact_path ]]; then
        submit_path="$scratch/notary-submit.zip"
        rm -f -- "$submit_path"
        go run ./scripts/zip-macos-app.go "$artifact_path" "$submit_path"
    fi
    local submit_out
    submit_out=$(xcrun notarytool submit "$submit_path" --wait --output-format json "${notary_args[@]}")
    rm -f -- "$scratch/notary-submit.zip"
    local status
    status=$(printf '%s' "$submit_out" | sed -nE 's/.*"status"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n1)
    if [[ $status != Accepted ]]; then
        printf 'Apple notarization did not accept artifact %s: %s\n' "$artifact_path" "$submit_out" >&2
        return 1
    fi

    local attempt action
    for action in staple validate; do
        for attempt in 1 2 3 4 5; do
            local stapler_out
            if stapler_out=$(xcrun stapler "$action" "$artifact_path" 2>&1); then
                break
            fi
            if [[ $stapler_out != *NSURLErrorDomain* || $attempt == 5 ]]; then
                printf 'xcrun stapler %s failed: %s\n' "$action" "$stapler_out" >&2
                return 1
            fi
            sleep $((attempt * 10))
        done
    done
}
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
        "${package[@]}" --format app --out "$out/MarkStack.app" --no-sign
        MARKSTACK_SKIP_ADHOC_SIGN=1 bash "$root/scripts/patch-macos-bundle.sh" "$out/MarkStack.app" "$root"
        sign_and_notarize_macos_app "$out/MarkStack.app"
        archive="$out/markstack-$version-darwin-$arch.zip"
        rm -f -- "$archive"
        go run ./scripts/zip-macos-app.go "$out/MarkStack.app" "$archive"
        if [[ ${MARKSTACK_BUILD_DMG:-0} == 1 ]]; then
            image_name="markstack-$version-darwin-$arch.dmg"
            image="$scratch/$image_name"
            rm -f -- "$out/$image_name"
            bash "$root/scripts/build-macos-dmg.sh" "$out/MarkStack.app" "$image"
            if [[ -n $macos_signing_identity ]]; then
                codesign --force --timestamp ${macos_signing_keychain_args[@]+"${macos_signing_keychain_args[@]}"} --sign "$macos_signing_identity" "$image"
                codesign --verify --strict "$image"
                notarize_macos_artifact "$image"
            fi
            mv -- "$image" "$out/$image_name"
        fi
        ;;
    windows)
        go run ./scripts/patch-windows-program.go "$program"
        windows_signing=()
        if [[ $channel == beta || -z ${WINDOWS_CERTIFICATE:-} ]]; then windows_signing=(--no-sign); fi
        go tool viva sign --target windows --program "$program" "${windows_signing[@]}"
        "${package[@]}" --format nsis,zip --out "$out" \
            --file "$root/internal/bundledfont/font/OFL.txt=PDF-Font-OFL.txt" \
            --file "$root/assets/fonts/OFL.txt=Code-Font-OFL.txt" \
            --file "$root/assets/fonts/OpenSans-OFL.txt=OpenSans-OFL.txt" \
            --file "$root/assets/lucide/LICENSE=Lucide-LICENSE.txt" \
            --file "$root/assets/markverse-icons/LICENSE=Markverse-Icons-MIT.txt" \
            --file "$root/internal/i18n/LICENSE.markverse=Markverse-I18n-MIT.txt" \
            --file "$root/THIRD-PARTY-NOTICES.txt=THIRD-PARTY-NOTICES.txt" \
            --file "$root/assets/third-party/LICENSE.oksvg=Media-LICENSE.oksvg.txt" \
            --file "$root/assets/third-party/LICENSE.rasterx=Media-LICENSE.rasterx.txt" \
            --file "$root/assets/third-party/LICENSE.x-image=Media-LICENSE.x-image.txt" \
            --file "$root/assets/third-party/LICENSE.math-outlines=Math-Outlines-OFL.txt" \
            --file "$root/assets/third-party/NOTICE=Media-NOTICE.txt" "${windows_signing[@]}"
        ;;
    linux)
        "${package[@]}" --format tar.gz,deb --out "$scratch/linux" --no-sign
        go run ./scripts/patch-linux-package.go "$root" "$arch" "$out" "$scratch/linux/"*.tar.gz "$scratch/linux/"*.deb
        ;;
esac

# Single-platform builds emit only one OS/arch artifact slice. When a combined
# release SHA256SUMS is provided (e.g. after scripts/build-update-feed.sh),
# verify packaging/{homebrew,scoop,winget} manifests match the release version
# and real checksums without writing placeholder hashes into the repository.
if [[ -n ${MARKSTACK_PACKAGING_CHECKSUMS:-} ]]; then
    node "$root/scripts/sync-packaging-manifests.mjs" \
        --version "$version" \
        --checksums "$MARKSTACK_PACKAGING_CHECKSUMS" \
        --check \
        --root "$root"
fi
