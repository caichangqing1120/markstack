#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 || $1 != *.app || $2 != *.dmg ]]; then
    printf 'usage: bash scripts/build-macos-dmg.sh APP_PATH OUTPUT.dmg\n' >&2
    exit 2
fi
app_path=$1 output=$2
if [[ ! -d "$app_path/Contents" || -L "$app_path" || ! -f "$app_path/Contents/Info.plist" ]]; then
    printf 'input must be an application bundle with Info.plist\n' >&2
    exit 1
fi
if [[ -e "$output" || -L "$output" ]]; then
    printf 'refusing to overwrite an existing disk image: %s\n' "$output" >&2
    exit 1
fi
command -v hdiutil >/dev/null
mkdir -p -- "$(dirname -- "$output")"
output="$(cd -- "$(dirname -- "$output")" && pwd -P)/$(basename -- "$output")"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/markstack-dmg.XXXXXX")
trap 'rm -rf -- "$scratch"' EXIT
mkdir "$scratch/Install"
ditto "$app_path" "$scratch/Install/$(basename -- "$app_path")"
ln -s /Applications "$scratch/Install/Applications"
cat > "$scratch/Install/Read Me.txt" <<'TEXT'
墨栈 MarkStack

将应用拖到 Applications 文件夹即可安装。更新前请保存文档并退出旧版。
首次打开未公证版本时，请在系统设置 → 隐私与安全性中确认“仍要打开”。
此镜像不会修改你的文档或应用设置。

Drag the application into Applications to install. Save your work and quit the
previous version before replacing it. For an unnotarized build, use System
Settings → Privacy & Security → Open Anyway after reviewing its source.
This image does not modify your documents or application settings.
TEXT
hdiutil create -quiet -fs HFS+ -format UDZO -volname MarkStack -srcfolder "$scratch/Install" "$output"
hdiutil verify -quiet "$output"
printf '%s\n' "$output"
