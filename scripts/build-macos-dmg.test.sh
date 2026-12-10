#!/usr/bin/env bash
set -euo pipefail

if [[ $(uname -s) != Darwin ]]; then
    printf 'SKIP: macOS disk-image verification needs hdiutil\n'
    exit 0
fi
root=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d "${TMPDIR:-/tmp}/markstack-dmg-test.XXXXXX")
mounted=0
cleanup() {
    if [[ $mounted == 1 ]]; then hdiutil detach -quiet "$scratch/mount"; fi
    rm -rf -- "$scratch"
}
trap cleanup EXIT
app_path="$scratch/source with spaces/MarkStack.app"
mkdir -p "$app_path/Contents/Resources" "$scratch/mount"
printf '<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>test.markstack.disk-image</string></dict></plist>\n' > "$app_path/Contents/Info.plist"
printf 'license fixture\n' > "$app_path/Contents/Resources/notice.txt"
image="$scratch/result with spaces/MarkStack.dmg"
bash "$root/scripts/build-macos-dmg.sh" "$app_path" "$image" >/dev/null
hdiutil imageinfo -plist "$image" > "$scratch/info.plist"
[[ $(/usr/libexec/PlistBuddy -c 'Print :Format' "$scratch/info.plist") == UDZO ]]
hdiutil attach -quiet -readonly -nobrowse -mountpoint "$scratch/mount" "$image"
mounted=1
[[ $(readlink "$scratch/mount/Applications") == /Applications ]]
cmp "$app_path/Contents/Resources/notice.txt" "$scratch/mount/MarkStack.app/Contents/Resources/notice.txt"
[[ -s "$scratch/mount/Read Me.txt" ]]
if bash "$root/scripts/build-macos-dmg.sh" "$app_path" "$image" >/dev/null 2>&1; then
    printf 'FAIL: existing disk image was overwritten\n' >&2
    exit 1
fi
printf 'PASS: read-only DMG, Applications link, bundle notices and overwrite protection\n'
