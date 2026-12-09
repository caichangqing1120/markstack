#!/usr/bin/env bash
# Auditable installer for unsigned (ad-hoc signed) MarkStack macOS releases.
# Read every line before running:
#   1. Detects CPU architecture (arm64 / amd64) and download source (auto / cnb / github).
#   2. Resolves target release tag (default: latest release from primary source, with automatic fallback).
#   3. Downloads release ZIP + SHA256SUMS (and latest.json + latest.json.sig when an Ed25519 public key is supplied),
#      automatically falling back between CNB and GitHub if the primary source fails.
#   4. Verifies SHA-256 digest (matching both bare and ./-prefixed SHA256SUMS entries) and optional Ed25519 feed signature.
#   5. Extracts MarkStack.app with ditto, clears com.apple.quarantine, verifies/applies ad-hoc codesign.
#   6. Installs MarkStack.app to /Applications (or ~/Applications when --dest is passed or /Applications is not writable).
set -euo pipefail

REPO="${MARKSTACK_REPO:-caichangqing1120/markstack}"
CNB_REPO="${MARKSTACK_CNB_REPO:-caichangqing1120/markstack}"
INSTALL_SOURCE="${MARKSTACK_INSTALL_SOURCE:-auto}"
BASE_URL_OVERRIDE="${MARKSTACK_INSTALL_BASE_URL:-}"
GITHUB_WEB_BASE="${MARKSTACK_GITHUB_WEB_BASE:-https://github.com}"
GITHUB_API_BASE="${MARKSTACK_GITHUB_API_BASE:-https://api.github.com}"
CNB_WEB_BASE="${MARKSTACK_CNB_WEB_BASE:-https://cnb.cool}"
PUBLIC_KEY="${MARKSTACK_UPDATE_PUBLIC_KEY:-}"
VERSION=""
DEST=""
VERIFY_ONLY=0
DRY_RUN=0

usage() {
    cat <<'EOF'
Usage: bash scripts/install-macos.sh [options]

Options:
  --version vX.Y.Z       Install a specific release tag (default: latest)
  --source auto|cnb|github
                         Download source with automatic bidirectional fallback
                         (default: auto — prefers CNB under zh* locales, else GitHub;
                         or set MARKSTACK_INSTALL_SOURCE)
  --dest DIR             Target Applications directory (default: /Applications, fallback ~/Applications)
  --public-key BASE64    Verify latest.json.sig against this 32-byte Ed25519 public key (or set MARKSTACK_UPDATE_PUBLIC_KEY)
  --base-url URL         Override asset base URL directly (highest priority; disables dual-source fallback)
  --verify-only          Download and verify checksum/signature without modifying installed apps
  --dry-run              Print resolved URLs and actions without downloading or installing
  -h, --help             Show this help message
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --version)
            VERSION="${2:-}"
            shift 2
            ;;
        --source)
            INSTALL_SOURCE="${2:-}"
            shift 2
            ;;
        --dest)
            DEST="${2:-}"
            shift 2
            ;;
        --public-key)
            PUBLIC_KEY="${2:-}"
            shift 2
            ;;
        --base-url)
            BASE_URL_OVERRIDE="${2:-}"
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

validate_repo_slug() {
    local label="$1" slug="$2"
    if [[ ! "$slug" =~ ^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$ ]] || [[ "$slug" == *..* ]]; then
        printf 'error: invalid %s slug: %s\n' "$label" "$slug" >&2
        exit 2
    fi
}

is_valid_release_tag() {
    local tag="$1"
    [[ "$tag" =~ ^(beta-)?v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.]+)?$ ]] && [[ "$tag" != *..* ]]
}

validate_repo_slug "GitHub repository" "$REPO"
validate_repo_slug "CNB repository" "$CNB_REPO"

SOURCE_ORDER=()
case "$INSTALL_SOURCE" in
    cnb)
        SOURCE_ORDER=(cnb github)
        ;;
    github)
        SOURCE_ORDER=(github cnb)
        ;;
    auto)
        locale_tag="${LC_ALL:-${LANG:-}}"
        locale_lc="$(printf '%s' "$locale_tag" | tr '[:upper:]' '[:lower:]')"
        if [[ "$locale_lc" == zh* ]]; then
            SOURCE_ORDER=(cnb github)
        else
            SOURCE_ORDER=(github cnb)
        fi
        ;;
    *)
        printf 'error: invalid --source value: %s (expected auto, cnb, or github)\n' "$INSTALL_SOURCE" >&2
        exit 2
        ;;
esac

if [[ -n "$VERSION" ]] && ! is_valid_release_tag "$VERSION"; then
    printf 'error: invalid release tag format: %s\n' "$VERSION" >&2
    exit 2
fi

if [[ "$(uname -s)" != "Darwin" && "$DRY_RUN" != 1 && "$VERIFY_ONLY" != 1 ]]; then
    printf 'error: this installer is intended for macOS (Darwin).\n' >&2
    exit 1
fi

raw_arch="${MARKSTACK_TEST_ARCH:-$(uname -m)}"
case "$raw_arch" in
    arm64|aarch64) ARCH="arm64" ;;
    x86_64|amd64) ARCH="amd64" ;;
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

fetch_url() {
    local url="$1" out="$2"
    if [[ "$url" == file://* ]]; then
        local src_path="${url#file://}"
        [[ -f "$src_path" ]] || return 1
        cp -- "$src_path" "$out"
    else
        curl -fL --proto '=https' --tlsv1.2 --retry 3 -o "$out" "$url"
    fi
}

fetch_probe_url() {
    local url="$1" out="$2" accept="${3:-}"
    if [[ "$url" == file://* ]]; then
        local src_path="${url#file://}"
        [[ -f "$src_path" ]] || return 1
        cp -- "$src_path" "$out"
    elif [[ -n "$accept" ]]; then
        curl -fsSL --proto '=https' --tlsv1.2 --retry 2 -H "Accept: $accept" -o "$out" "$url"
    else
        curl -fsSL --proto '=https' --tlsv1.2 --retry 2 -o "$out" "$url"
    fi
}

extract_tag_from_json() {
    local json_file="$1"
    python3 - "$json_file" <<'PY'
import json, re, sys

try:
    with open(sys.argv[1], "r", encoding="utf-8") as fh:
        data = json.load(fh)
except Exception:
    sys.exit(1)

raw = ""
if isinstance(data, dict):
    latest = data.get("latest")
    if isinstance(latest, dict) and isinstance(latest.get("version"), str):
        raw = latest["version"].strip()
    elif isinstance(data.get("version"), str):
        raw = data["version"].strip()
    elif isinstance(data.get("tag_name"), str):
        raw = data["tag_name"].strip()

if not raw:
    sys.exit(1)
if re.match(r"^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.]+)?$", raw):
    raw = "v" + raw
print(raw)
PY
}

resolve_latest_for_source() {
    local src="$1" dir="$2" resolved=""
    case "$src" in
        cnb)
            local cnb_feed="${CNB_WEB_BASE%/}/${CNB_REPO}/-/releases/latest/download/latest.json"
            if fetch_probe_url "$cnb_feed" "$dir/probe-latest.json" 2>/dev/null; then
                resolved="$(extract_tag_from_json "$dir/probe-latest.json" 2>/dev/null || true)"
            fi
            ;;
        github)
            local gh_feed="${GITHUB_WEB_BASE%/}/${REPO}/releases/latest/download/latest.json"
            if fetch_probe_url "$gh_feed" "$dir/probe-latest.json" 2>/dev/null; then
                resolved="$(extract_tag_from_json "$dir/probe-latest.json" 2>/dev/null || true)"
            fi
            if [[ -z "$resolved" ]]; then
                local api_url="${GITHUB_API_BASE%/}/repos/${REPO}/releases/latest"
                if fetch_probe_url "$api_url" "$dir/probe-api.json" "application/vnd.github+json" 2>/dev/null; then
                    resolved="$(extract_tag_from_json "$dir/probe-api.json" 2>/dev/null || true)"
                fi
            fi
            ;;
        custom)
            local custom_feed="${BASE_URL_OVERRIDE%/}/latest.json"
            if fetch_probe_url "$custom_feed" "$dir/probe-latest.json" 2>/dev/null; then
                resolved="$(extract_tag_from_json "$dir/probe-latest.json" 2>/dev/null || true)"
            fi
            if [[ -z "$resolved" ]]; then
                local api_url="${GITHUB_API_BASE%/}/repos/${REPO}/releases/latest"
                if fetch_probe_url "$api_url" "$dir/probe-api.json" "application/vnd.github+json" 2>/dev/null; then
                    resolved="$(extract_tag_from_json "$dir/probe-api.json" 2>/dev/null || true)"
                fi
            fi
            ;;
    esac
    if [[ -n "$resolved" ]] && is_valid_release_tag "$resolved"; then
        printf '%s\n' "$resolved"
        return 0
    fi
    return 1
}

source_asset_base_url() {
    local src="$1" tag="$2"
    case "$src" in
        custom) printf '%s\n' "${BASE_URL_OVERRIDE%/}" ;;
        cnb)    printf '%s\n' "${CNB_WEB_BASE%/}/${CNB_REPO}/-/releases/download/${tag}" ;;
        github) printf '%s\n' "${GITHUB_WEB_BASE%/}/${REPO}/releases/download/${tag}" ;;
    esac
}

archive_name_for_tag() {
    local tag="$1"
    local ver_num="${tag#beta-}"
    ver_num="${ver_num#v}"
    printf 'markstack-%s-darwin-%s.zip\n' "$ver_num" "$ARCH"
}

# Verify raw 64-byte Ed25519 signature (RFC 8032 §5.1.7) using Python 3 stdlib only
# (works identically on macOS LibreSSL systems without Xcode or pip packages, and Linux).
verify_ed25519_rfc8032() {
    local pub_b64="$1" msg_file="$2" sig_file="$3"
    python3 - "$pub_b64" "$msg_file" "$sig_file" <<'PY'
import base64, hashlib, sys

Q = 2**255 - 19
L = 2**252 + 27742317777372353535851937790883648493
D = (-121665 * pow(121666, Q - 2, Q)) % Q
I = pow(2, (Q - 1) // 4, Q)

def xrecover(y):
    xx = (y * y - 1) * pow(D * y * y + 1, Q - 2, Q) % Q
    x = pow(xx, (Q + 3) // 8, Q)
    if (x * x - xx) % Q != 0:
        x = (x * I) % Q
    if (x * x - xx) % Q != 0:
        return None
    return (Q - x) if (x & 1) else x

BY = 4 * pow(5, Q - 2, Q) % Q
BX = xrecover(BY)
B = (BX % Q, BY % Q, 1, (BX * BY) % Q)

def ed_add(P, R):
    x1, y1, z1, t1 = P
    x2, y2, z2, t2 = R
    a = (y1 - x1) * (y2 - x2) % Q
    b = (y1 + x1) * (y2 + x2) % Q
    c = 2 * D * t1 * t2 % Q
    d = 2 * z1 * z2 % Q
    e, f, g, h = (b - a) % Q, (d - c) % Q, (d + c) % Q, (b + a) % Q
    return (e * f % Q, g * h % Q, f * g % Q, e * h % Q)

def ed_mul(P, e):
    res = (0, 1, 1, 0)
    cur = P
    while e > 0:
        if e & 1:
            res = ed_add(res, cur)
        cur = ed_add(cur, cur)
        e >>= 1
    return res

def encode_point(P):
    x, y, z, _ = P
    zi = pow(z, Q - 2, Q)
    xp, yp = (x * zi) % Q, (y * zi) % Q
    b = bytearray(yp.to_bytes(32, "little"))
    b[31] |= (xp & 1) << 7
    return bytes(b)

def decode_point(enc):
    if len(enc) != 32:
        return None
    y = int.from_bytes(enc, "little") & ((1 << 255) - 1)
    sign = (enc[31] >> 7) & 1
    if y >= Q:
        return None
    x = xrecover(y)
    if x is None or (x == 0 and sign == 1):
        return None
    if (x & 1) != sign:
        x = Q - x
    return (x, y, 1, (x * y) % Q)

pub = base64.b64decode(sys.argv[1].strip(), validate=True)
msg = open(sys.argv[2], "rb").read()
sig = base64.b64decode(open(sys.argv[3], "rb").read().strip(), validate=True)
if len(pub) != 32 or len(sig) != 64:
    sys.exit(1)
R_bytes, S_bytes = sig[:32], sig[32:]
S = int.from_bytes(S_bytes, "little")
if S >= L:
    sys.exit(1)
A = decode_point(pub)
R = decode_point(R_bytes)
if A is None or R is None:
    sys.exit(1)
k = int.from_bytes(hashlib.sha512(R_bytes + pub + msg).digest(), "little") % L
lhs = encode_point(ed_mul(B, S))
rhs = encode_point(ed_add(R, ed_mul(A, k)))
if lhs != rhs:
    sys.exit(1)
PY
}

if [[ "$DRY_RUN" == 1 ]]; then
    preview_version="${VERSION:-v1.2.6}"
    preview_archive="$(archive_name_for_tag "$preview_version")"
    if [[ -n "$BASE_URL_OVERRIDE" ]]; then
        preview_source="custom (--base-url)"
        preview_base="$(source_asset_base_url custom "$preview_version")"
    else
        preview_source="${SOURCE_ORDER[0]} (fallback: ${SOURCE_ORDER[1]})"
        preview_base="$(source_asset_base_url "${SOURCE_ORDER[0]}" "$preview_version")"
    fi
    printf 'MarkStack macOS installer\n'
    printf '  Source:      %s\n' "$preview_source"
    printf '  Release:     %s (%s)\n' "$preview_version" "$ARCH"
    printf '  Archive URL: %s/%s\n' "$preview_base" "$preview_archive"
    printf '  Checksums:   %s/SHA256SUMS\n' "$preview_base"
    printf '  Destination: %s/MarkStack.app\n' "$DEST"
    printf '[dry-run] Would download, verify SHA-256 (and Ed25519 if public key provided), extract, clear quarantine, verify ad-hoc signature, and install.\n'
    exit 0
fi

workdir="$(mktemp -d "${TMPDIR:-/tmp}/markstack-install.XXXXXX")"
trap 'rm -rf -- "$workdir"' EXIT

download_and_verify_from_source() {
    local src="$1"
    local stage="$workdir/source-$src"
    rm -rf -- "$stage"
    mkdir -p "$stage"

    local resolved_tag="$VERSION"
    if [[ -z "$resolved_tag" ]]; then
        if ! resolved_tag="$(resolve_latest_for_source "$src" "$stage")"; then
            printf 'warning: [%s] could not resolve latest release tag\n' "$src" >&2
            return 1
        fi
    fi

    local archive_name base_url archive_url sums_url
    archive_name="$(archive_name_for_tag "$resolved_tag")"
    base_url="$(source_asset_base_url "$src" "$resolved_tag")"
    archive_url="${base_url}/${archive_name}"
    sums_url="${base_url}/SHA256SUMS"

    printf 'MarkStack macOS installer\n'
    printf '  Source:      %s\n' "$src"
    printf '  Release:     %s (%s)\n' "$resolved_tag" "$ARCH"
    printf '  Archive URL: %s\n' "$archive_url"
    printf '  Checksums:   %s\n' "$sums_url"
    printf '  Destination: %s/MarkStack.app\n' "$DEST"

    printf '[1/4] Downloading archive and SHA256SUMS from %s...\n' "$src"
    if ! fetch_url "$archive_url" "$stage/$archive_name"; then
        printf 'warning: [%s] failed to download %s\n' "$src" "$archive_url" >&2
        return 1
    fi
    if ! fetch_url "$sums_url" "$stage/SHA256SUMS"; then
        printf 'warning: [%s] failed to download %s\n' "$src" "$sums_url" >&2
        return 1
    fi

    printf '[2/4] Verifying SHA-256 checksum...\n'
    # Match bare filename, ./filename (written by build-update-feed.sh), *filename, or *./filename.
    local expected actual actual_lc expected_lc
    expected="$(awk -v name="$archive_name" '
        {
            target = $2
            sub(/^\*/, "", target)
            sub(/^\.\//, "", target)
            if (target == name) { print $1; exit }
        }
    ' "$stage/SHA256SUMS")"
    if [[ ! "$expected" =~ ^[0-9a-fA-F]{64}$ ]]; then
        printf 'error: [%s] %s entry not found in SHA256SUMS\n' "$src" "$archive_name" >&2
        return 1
    fi
    actual="$(shasum -a 256 "$stage/$archive_name" | awk '{ print $1 }')"
    actual_lc="$(printf '%s' "$actual" | tr '[:upper:]' '[:lower:]')"
    expected_lc="$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')"
    if [[ "$actual_lc" != "$expected_lc" ]]; then
        printf 'error: [%s] SHA-256 mismatch!\n  expected: %s\n  actual:   %s\n' "$src" "$expected_lc" "$actual_lc" >&2
        return 1
    fi
    printf '  SHA-256 OK: %s\n' "$actual_lc"

    if [[ -n "$PUBLIC_KEY" ]]; then
        printf '[2b/4] Verifying Ed25519 signature on latest.json...\n'
        if ! fetch_url "${base_url}/latest.json" "$stage/latest.json"; then
            printf 'warning: [%s] failed to download %s/latest.json\n' "$src" "$base_url" >&2
            return 1
        fi
        if ! fetch_url "${base_url}/latest.json.sig" "$stage/latest.json.sig"; then
            printf 'warning: [%s] failed to download %s/latest.json.sig\n' "$src" "$base_url" >&2
            return 1
        fi
        if ! verify_ed25519_rfc8032 "$PUBLIC_KEY" "$stage/latest.json" "$stage/latest.json.sig"; then
            printf 'error: [%s] Ed25519 signature verification failed for latest.json!\n' "$src" >&2
            return 1
        fi
        if ! grep -qi "$actual_lc" "$stage/latest.json"; then
            printf 'error: [%s] archive SHA-256 %s is not listed in Ed25519-signed latest.json\n' "$src" "$actual_lc" >&2
            return 1
        fi
        printf '  Ed25519 feed signature & asset digest OK.\n'
    fi

    VERIFIED_ARCHIVE_PATH="$stage/$archive_name"
    return 0
}

VERIFIED_ARCHIVE_PATH=""
if [[ -n "$BASE_URL_OVERRIDE" ]]; then
    if ! download_and_verify_from_source custom; then
        exit 1
    fi
else
    succeeded=0
    total_sources="${#SOURCE_ORDER[@]}"
    for idx in "${!SOURCE_ORDER[@]}"; do
        candidate="${SOURCE_ORDER[$idx]}"
        if download_and_verify_from_source "$candidate"; then
            succeeded=1
            break
        fi
        next_idx=$((idx + 1))
        if (( next_idx < total_sources )); then
            printf 'notice: primary source "%s" failed; automatically falling back to "%s"...\n' \
                "$candidate" "${SOURCE_ORDER[$next_idx]}" >&2
        fi
    done
    if [[ "$succeeded" != 1 ]]; then
        printf 'error: failed to download and verify MarkStack from both sources (%s, %s)\n' \
            "${SOURCE_ORDER[0]}" "${SOURCE_ORDER[1]}" >&2
        exit 1
    fi
fi

if [[ "$VERIFY_ONLY" == 1 ]]; then
    printf 'Verification succeeded (--verify-only); no files installed.\n'
    exit 0
fi

printf '[3/4] Extracting bundle and verifying ad-hoc signature...\n'
mkdir -p "$workdir/extract"
ditto -xk "$VERIFIED_ARCHIVE_PATH" "$workdir/extract"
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
