#!/usr/bin/env bash
# Package a Linux MarkStack AppImage (or stage its AppDir with --stage-only).
set -euo pipefail
umask 022

usage() {
    cat <<'EOF'
Usage: bash scripts/package-appimage.sh [--stage-only] {amd64|arm64} [VERSION] [OUTPUT_DIR]

Options:
  --stage-only   Populate AppDir without invoking appimagetool (useful on non-Linux hosts or CI dry runs)
EOF
}

STAGE_ONLY=0
if [[ "${1:-}" == "--stage-only" ]]; then
    STAGE_ONLY=1
    shift
fi
if [[ $# -lt 1 || $# -gt 3 || ( "$1" != "amd64" && "$1" != "arm64" ) ]]; then
    usage >&2
    exit 2
fi

arch="$1"
version="${2:-0.0.0-dev}"
out_dir="${3:-build}"

case "$arch" in
    amd64) appimage_arch="x86_64" ;;
    arm64) appimage_arch="aarch64" ;;
esac

root="$(cd -- "$(dirname -- "$0")/.." && pwd -P)"
cd "$root"
mkdir -p "$out_dir"
out_abs="$(cd -- "$out_dir" && pwd -P)"

stage="$(mktemp -d "${out_abs}/.markstack-appimage.XXXXXX")"
if [[ "$STAGE_ONLY" != 1 ]]; then
    trap 'rm -rf -- "$stage"' EXIT
fi

appdir="${stage}/MarkStack.AppDir"
install -d -m 0755 \
    "${appdir}/usr/bin" \
    "${appdir}/usr/share/applications" \
    "${appdir}/usr/share/icons/hicolor/1024x1024/apps" \
    "${appdir}/usr/share/icons/hicolor/scalable/mimetypes" \
    "${appdir}/usr/share/doc/markstack"

commit="$(git rev-parse HEAD 2>/dev/null || printf 'unknown')"
ldflags="-s -w -buildid= -X markstack/internal/buildinfo.Version=${version} -X markstack/internal/buildinfo.Commit=${commit}"
GOOS=linux GOARCH="${arch}" CGO_ENABLED=0 go build -trimpath -ldflags "${ldflags}" -o "${appdir}/usr/bin/markstack" ./cmd/markstack
chmod 0755 "${appdir}/usr/bin/markstack"

cat > "${appdir}/AppRun" <<'EOF'
#!/usr/bin/env sh
HERE="$(dirname "$(readlink -f "$0")")"
exec "${HERE}/usr/bin/markstack" "$@"
EOF
chmod 0755 "${appdir}/AppRun"

cat > "${appdir}/markstack.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=MarkStack
Name[zh_CN]=墨栈
Comment=Local-first bilingual Markdown editor (Zero WebView)
Comment[zh_CN]=本地优先的中英双语原生 Markdown 编辑器
Exec=markstack %U
Icon=markstack
Terminal=false
Categories=Office;TextEditor;Utility;
MimeType=text/markdown;text/x-markdown;text/csv;text/tab-separated-values;text/plain;
StartupWMClass=markstack
EOF
install -m 0644 "${appdir}/markstack.desktop" "${appdir}/usr/share/applications/markstack.desktop"
for mime in text-markdown text-x-markdown; do
    install -m 0644 "${root}/internal/documenticon/markdown.svg" "${appdir}/usr/share/icons/hicolor/scalable/mimetypes/${mime}.svg"
done
install -m 0644 "${root}/assets/markstack-icon.png" "${appdir}/markstack.png"
install -m 0644 "${root}/assets/markstack-icon.png" "${appdir}/usr/share/icons/hicolor/1024x1024/apps/markstack.png"
install -m 0644 "${root}/internal/bundledfont/font/OFL.txt" "${appdir}/usr/share/doc/markstack/PDF-Font-OFL.txt"
install -m 0644 "${root}/assets/fonts/OFL.txt" "${appdir}/usr/share/doc/markstack/Code-Font-OFL.txt"
install -m 0644 "${root}/assets/fonts/OpenSans-OFL.txt" "${appdir}/usr/share/doc/markstack/OpenSans-OFL.txt"
install -m 0644 "${root}/assets/lucide/LICENSE" "${appdir}/usr/share/doc/markstack/Lucide-LICENSE.txt"
install -m 0644 "${root}/assets/markverse-icons/LICENSE" "${appdir}/usr/share/doc/markstack/Markverse-Icons-MIT.txt"
install -m 0644 "${root}/internal/i18n/LICENSE.markverse" "${appdir}/usr/share/doc/markstack/Markverse-I18n-MIT.txt"
install -m 0644 "${root}/THIRD-PARTY-NOTICES.txt" "${appdir}/usr/share/doc/markstack/THIRD-PARTY-NOTICES.txt"
for media_notice in LICENSE.oksvg LICENSE.rasterx LICENSE.x-image LICENSE.math-outlines NOTICE; do
    install -m 0644 "${root}/assets/third-party/$media_notice" "${appdir}/usr/share/doc/markstack/Media-$media_notice.txt"
done

if [[ "$STAGE_ONLY" == 1 ]]; then
    target_dir="${out_abs}/MarkStack-${version}-linux-${arch}.AppDir"
    rm -rf -- "$target_dir"
    mv "$appdir" "$target_dir"
    rmdir "$stage" 2>/dev/null || true
    printf 'Staged AppDir: %s\n' "$target_dir"
    exit 0
fi

if ! command -v appimagetool >/dev/null 2>&1; then
    printf 'error: appimagetool not found in PATH. Install appimagetool or pass --stage-only.\n' >&2
    exit 1
fi

output="${out_abs}/MarkStack-${version}-linux-${appimage_arch}.AppImage"
ARCH="${appimage_arch}" appimagetool --no-appstream "${appdir}" "${output}"
chmod 0755 "${output}"
printf 'Built AppImage: %s\n' "$output"
