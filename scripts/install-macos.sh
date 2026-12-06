#!/usr/bin/env bash
# Auditable installer for unsigned (ad-hoc signed) MarkStack macOS releases.
# Read every line before running:
#   1. Detects CPU architecture (arm64 / amd64).
#   2. Resolves target release tag (default: latest GitHub release).
#   3. Downloads release ZIP + SHA256SUMS from github.com/caichangqing1120/markstack.
#   4. Verifies SHA-256 digest (and fails closed if verification does not match).
#   5. Extracts MarkStack.app with ditto, clears com.apple.quarantine, verifies/applies ad-hoc codesign.
#   6. Installs MarkStack.app to /Applications (or ~/Applications when --dest is passed or /Applications is not writable).
set -euo pipefail

REPO="${MARKSTACK_REPO:-caichangqing1120/markstack}"
VERSION=""
DEST=""
VERIFY_ONLY=0
DRY_RUN=0

usage() {
    cat <<'EOF'
Usage: bash scripts/install-macos.sh [options]

Options:
  --version vX.Y.Z   Install a specific release tag (default: latest)
  --dest DIR         Target Applications directory (default: /Applications, fallback ~/Applications)
  --verify-only      Download and verify SHA-256 without modifying installed apps
  --dry-run          Print resolved URLs and actions without downloading or installing
  -h, --help         Show this help message
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --version)
            VERSION="${2:-}"
            shift 2
            ;;
        --dest)
            DEST="${2:-}"
            shift 2
            ;;
        --verify-only)
            VERIFY_ONLY=1
            shift
            ;;
        --dry-run)
            DRY_RUN=1
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            printf 'error: unknown option: %s\n' "$1" >&2
            usage >&2
            exit 2
            ;;
    esac
done

if [[ "$(uname -s)" != "Darwin" && "$DRY_RUN" != 1 ]]; then
    printf 'error: this installer is intended for macOS (Darwin).\n' >&2
    exit 1
fi

raw_arch="$(uname -m)"
case "$raw_arch" in
    arm64|aarch64) ARCH="arm64" ;;
    x86_64) ARCH="amd64" ;;
    *)
        printf 'error: unsupported architecture: %s\n' "$raw_arch" >&2
        exit 1
        ;;
esac

if [[ -z "$DEST" ]]; then
    if [[ -d /Applications && -w /Applications ]]; then
        DEST="/Applications"
    else
        DEST="$HOME/Applications"
    fi
fi

if [[ -z "$VERSION" ]]; then
    if [[ "$DRY_RUN" == 1 ]]; then
        VERSION="v1.2.0"
    else
        api_url="https://api.github.com/repos/${REPO}/releases/latest"
        VERSION="$(curl -fsSL -H 'Accept: application/vnd.github+json' "$api_url" \
            | sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n1)"
        if [[ -z "$VERSION" ]]; then
            printf 'error: could not determine latest release tag from %s\n' "$api_url" >&2
            exit 1
        fi
    fi
fi

if [[ ! "$VERSION" =~ ^(beta-)?v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.]+)?$ ]]; then
    printf 'error: invalid release tag format: %s\n' "$VERSION" >&2
    exit 2
fi

ver_num="${VERSION#beta-}"
ver_num="${ver_num#v}"
archive_name="markstack-${ver_num}-darwin-${ARCH}.zip"
base_url="https://github.com/${REPO}/releases/download/${VERSION}"
archive_url="${base_url}/${archive_name}"
sums_url="${base_url}/SHA256SUMS"

printf 'MarkStack macOS installer\n'
printf '  Release:     %s (%s)\n' "$VERSION" "$ARCH"
printf '  Archive URL: %s\n' "$archive_url"
printf '  Checksums:   %s\n' "$sums_url"
printf '  Destination: %s/MarkStack.app\n' "$DEST"

if [[ "$DRY_RUN" == 1 ]]; then
    printf '[dry-run] Would download, verify SHA-256, extract, clear com.apple.quarantine, verify ad-hoc signature, and install.\n'
    exit 0
fi

workdir="$(mktemp -d "${TMPDIR:-/tmp}/markstack-install.XXXXXX")"
trap 'rm -rf -- "$workdir"' EXIT

printf '[1/4] Downloading archive and SHA256SUMS...\n'
curl -fL --proto '=https' --tlsv1.2 --retry 3 -o "$workdir/$archive_name" "$archive_url"
curl -fL --proto '=https' --tlsv1.2 --retry 3 -o "$workdir/SHA256SUMS" "$sums_url"

printf '[2/4] Verifying SHA-256 checksum...\n'
expected="$(awk -v name="$archive_name" '$2 == name || $2 == ("*" name) { print $1; exit }' "$workdir/SHA256SUMS")"
if [[ ! "$expected" =~ ^[0-9a-fA-F]{64}$ ]]; then
    printf 'error: %s entry not found in SHA256SUMS\n' "$archive_name" >&2
    exit 1
fi
actual="$(shasum -a 256 "$workdir/$archive_name" | awk '{ print $1 }')"
actual_lc="$(printf '%s' "$actual" | tr '[:upper:]' '[:lower:]')"
expected_lc="$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')"
if [[ "$actual_lc" != "$expected_lc" ]]; then
    printf 'error: SHA-256 mismatch!\n  expected: %s\n  actual:   %s\n' "$expected_lc" "$actual_lc" >&2
    exit 1
fi
printf '  SHA-256 OK: %s\n' "$actual"

if [[ "$VERIFY_ONLY" == 1 ]]; then
    printf 'Verification succeeded (--verify-only); no files installed.\n'
    exit 0
fi

printf '[3/4] Extracting bundle and verifying ad-hoc signature...\n'
mkdir -p "$workdir/extract"
ditto -xk "$workdir/$archive_name" "$workdir/extract"
staged_app="$workdir/extract/MarkStack.app"
if [[ ! -d "$staged_app" || -L "$staged_app" ]]; then
    printf 'error: archive did not contain a regular MarkStack.app directory\n' >&2
    exit 1
fi
xattr -dr com.apple.quarantine "$staged_app" 2>/dev/null || true
if ! codesign --verify --deep --strict "$staged_app" 2>/dev/null; then
    codesign --force --deep --timestamp=none --sign - "$staged_app"
    codesign --verify --deep --strict "$staged_app"
fi

printf '[4/4] Installing to %s/MarkStack.app...\n' "$DEST"
mkdir -p "$DEST"
target_app="$DEST/MarkStack.app"
backup_app=""
if [[ -e "$target_app" ]]; then
    backup_app="$DEST/.MarkStack.app.prev.$$"
    mv "$target_app" "$backup_app"
fi
if mv "$staged_app" "$target_app"; then
    if [[ -n "$backup_app" ]]; then
        rm -rf -- "$backup_app"
    fi
else
    if [[ -n "$backup_app" ]]; then
        mv "$backup_app" "$target_app"
    fi
    exit 1
fi
xattr -dr com.apple.quarantine "$target_app" 2>/dev/null || true

printf 'Done! Launch MarkStack from %s or run:\n  open -a "%s"\n' "$target_app" "$target_app"
