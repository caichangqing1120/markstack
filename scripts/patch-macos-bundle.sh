#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
    printf 'usage: bash scripts/patch-macos-bundle.sh APP_PATH REPO_ROOT\n' >&2
    exit 2
fi

app=$1
root=$2
plist="$app/Contents/Info.plist"
if [[ ! -f "$plist" ]]; then
    printf 'missing Info.plist: %s\n' "$plist" >&2
    exit 1
fi

/usr/libexec/PlistBuddy -c "Set :CFBundleDevelopmentRegion zh-Hans" "$plist" 2>/dev/null || \
    /usr/libexec/PlistBuddy -c "Add :CFBundleDevelopmentRegion string zh-Hans" "$plist"
/usr/libexec/PlistBuddy -c "Delete :CFBundleLocalizations" "$plist" 2>/dev/null || true
/usr/libexec/PlistBuddy -c "Add :CFBundleLocalizations array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleLocalizations:0 string zh-Hans" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleLocalizations:1 string zh-Hant" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleLocalizations:2 string en" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleLocalizations:3 string ja" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleLocalizations:4 string ko" "$plist"
/usr/libexec/PlistBuddy -c "Delete :CFBundleAllowMixedLocalizations" "$plist" 2>/dev/null || true
/usr/libexec/PlistBuddy -c "Add :CFBundleAllowMixedLocalizations bool true" "$plist"

# Register MarkStack as a first-class macOS Markdown / RichHTML / PlainText editor for Finder double-click & Open With.
/usr/libexec/PlistBuddy -c "Delete :CFBundleDocumentTypes" "$plist" 2>/dev/null || true
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0 dict" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeName string 'Markdown Document'" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeRole string Editor" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeIconFile string MarkdownDocument.icns" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:LSHandlerRank string Alternate" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeExtensions array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeExtensions:0 string md" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeExtensions:1 string markdown" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeExtensions:2 string mdown" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeExtensions:3 string mkd" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:CFBundleTypeExtensions:4 string mdx" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:LSItemContentTypes array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:0:LSItemContentTypes:0 string net.daringfireball.markdown" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1 dict" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:CFBundleTypeName string 'Tabular Data Document'" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:CFBundleTypeRole string Editor" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:LSHandlerRank string Alternate" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:CFBundleTypeExtensions array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:CFBundleTypeExtensions:0 string csv" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:CFBundleTypeExtensions:1 string tsv" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:LSItemContentTypes array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:LSItemContentTypes:0 string public.comma-separated-values-text" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:1:LSItemContentTypes:1 string public.tab-separated-values-text" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:2 dict" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:2:CFBundleTypeName string Folder" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:2:CFBundleTypeRole string Viewer" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:2:LSHandlerRank string Alternate" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:2:LSItemContentTypes array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:2:LSItemContentTypes:0 string public.folder" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3 dict" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:CFBundleTypeName string 'Text Document'" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:CFBundleTypeRole string Editor" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:LSHandlerRank string Alternate" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:CFBundleTypeExtensions array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:CFBundleTypeExtensions:0 string txt" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:CFBundleTypeExtensions:1 string mh" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:LSItemContentTypes array" "$plist"
/usr/libexec/PlistBuddy -c "Add :CFBundleDocumentTypes:3:LSItemContentTypes:0 string public.plain-text" "$plist"

plutil -lint "$plist" >/dev/null

for language in zh-Hans zh-Hant en ja ko; do
    mkdir -p "$app/Contents/Resources/$language.lproj"
done

font_license="$root/internal/bundledfont/font/OFL.txt"
GOOS= GOARCH= go -C "$root" run ./scripts/document-icon.go "$app/Contents/Resources/MarkdownDocument.icns"
install -m 0644 "$font_license" "$app/Contents/Resources/PDF-Font-OFL.txt"
cmp -s "$font_license" "$app/Contents/Resources/PDF-Font-OFL.txt"
printf 'font license  %s\n' "$app/Contents/Resources/PDF-Font-OFL.txt"

install -m 0644 "$root/assets/fonts/OFL.txt" "$app/Contents/Resources/Code-Font-OFL.txt"
install -m 0644 "$root/assets/fonts/OpenSans-OFL.txt" "$app/Contents/Resources/OpenSans-OFL.txt"
cmp -s "$root/assets/fonts/OFL.txt" "$app/Contents/Resources/Code-Font-OFL.txt"
cmp -s "$root/assets/fonts/OpenSans-OFL.txt" "$app/Contents/Resources/OpenSans-OFL.txt"

icon_license="$root/assets/lucide/LICENSE"
install -m 0644 "$icon_license" "$app/Contents/Resources/Lucide-LICENSE.txt"
cmp -s "$icon_license" "$app/Contents/Resources/Lucide-LICENSE.txt"
printf 'icon license  %s\n' "$app/Contents/Resources/Lucide-LICENSE.txt"

editorial_license="$root/assets/markverse-icons/LICENSE"
install -m 0644 "$editorial_license" "$app/Contents/Resources/Markverse-Icons-MIT.txt"
cmp -s "$editorial_license" "$app/Contents/Resources/Markverse-Icons-MIT.txt"
install -m 0644 "$root/internal/i18n/LICENSE.markverse" "$app/Contents/Resources/Markverse-I18n-MIT.txt"
install -m 0644 "$root/THIRD-PARTY-NOTICES.txt" "$app/Contents/Resources/THIRD-PARTY-NOTICES.txt"
for media_notice in LICENSE.oksvg LICENSE.rasterx LICENSE.x-image LICENSE.math-outlines NOTICE; do
    install -m 0644 "$root/assets/third-party/$media_notice" "$app/Contents/Resources/Media-$media_notice.txt"
    cmp -s "$root/assets/third-party/$media_notice" "$app/Contents/Resources/Media-$media_notice.txt"
done

if [[ "${MARKSTACK_SKIP_ADHOC_SIGN:-0}" != "1" ]] && command -v codesign >/dev/null 2>&1; then
    codesign --force --deep --timestamp=none --sign - "$app"
    codesign --verify --deep --strict "$app"
    printf 'ad-hoc signed %s\n' "$app"
fi
