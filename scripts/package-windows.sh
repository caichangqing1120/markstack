#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 2 || $# -gt 3 || $1 != --no-sign || ( $2 != amd64 && $2 != arm64 ) || ( $# == 3 && $3 != --portable-only ) ]]; then
    printf 'usage: bash scripts/package-windows.sh --no-sign {amd64|arm64} [--portable-only]\n' >&2
    exit 2
fi

root=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$root"
mkdir -p build
[[ ! -L build ]]
formats=nsis,zip
if [[ ${3:-} == --portable-only ]]; then
    formats=zip
fi

go tool viva package --target windows --arch "$2" --format "$formats" --no-sign --out build \
    --file internal/bundledfont/font/OFL.txt=PDF-Font-OFL.txt \
    --file assets/fonts/OFL.txt=Code-Font-OFL.txt \
    --file assets/fonts/OpenSans-OFL.txt=OpenSans-OFL.txt \
    --file assets/lucide/LICENSE=Lucide-LICENSE.txt \
    --file assets/markverse-icons/LICENSE=Markverse-Icons-MIT.txt \
    --file internal/i18n/LICENSE.markverse=Markverse-I18n-MIT.txt \
    --file THIRD-PARTY-NOTICES.txt=THIRD-PARTY-NOTICES.txt \
    --file assets/third-party/LICENSE.oksvg=Media-LICENSE.oksvg.txt \
    --file assets/third-party/LICENSE.rasterx=Media-LICENSE.rasterx.txt \
    --file assets/third-party/LICENSE.x-image=Media-LICENSE.x-image.txt \
    --file assets/third-party/LICENSE.math-outlines=Math-Outlines-OFL.txt \
    --file assets/third-party/NOTICE=Media-NOTICE.txt
