#!/usr/bin/env bash
# Auditable installer for unsigned (ad-hoc signed) MarkStack macOS releases.
# Read every line before running:
#   1. Detects CPU architecture (arm64 / amd64).
#   2. Resolves target release tag (default: latest GitHub release).
#   3. Downloads release ZIP + SHA256SUMS (and latest.json + latest.json.sig when an Ed25519 public key is supplied).
#   4. Verifies SHA-256 digest (matching both bare and ./-prefixed SHA256SUMS entries) and optional Ed25519 feed signature.
#   5. Extracts MarkStack.app with ditto, clears com.apple.quarantine, verifies/applies ad-hoc codesign.
#   6. Installs MarkStack.app to /Applications (or ~/Applications when --dest is passed or /Applications is not writable).
set -euo pipefail

REPO="${MARKSTACK_REPO:-caichangqing1120/markstack}"
BASE_URL_OVERRIDE="${MARKSTACK_INSTALL_BASE_URL:-}"
PUBLIC_KEY="${MARKSTACK_UPDATE_PUBLIC_KEY:-}"
VERSION=""
DEST=""
VERIFY_ONLY=0
DRY_RUN=0

usage() {
    cat <<'EOF'
Usage: bash scripts/install-macos.sh [options]

Options:
  --version vX.Y.Z     Install a specific release tag (default: latest)
  --dest DIR           Target Applications directory (default: /Applications, fallback ~/Applications)
  --public-key BASE64  Verify latest.json.sig against this 32-byte Ed25519 public key (or set MARKSTACK_UPDATE_PUBLIC_KEY)
  --base-url URL       Override asset base URL (for offline mirrors or local testing)
  --verify-only        Download and verify checksum/signature without modifying installed apps
  --dry-run            Print resolved URLs and actions without downloading or installing
  -h, --help           Show this help message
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
if [[ -n "$BASE_URL_OVERRIDE" ]]; then
    base_url="${BASE_URL_OVERRIDE%/}"
else
    base_url="https://github.com/${REPO}/releases/download/${VERSION}"
fi
archive_url="${base_url}/${archive_name}"
sums_url="${base_url}/SHA256SUMS"

fetch_url() {
    local url="$1" out="$2"
    if [[ "$url" == file://* ]]; then
        cp -- "${url#file://}" "$out"
    else
        curl -fL --proto '=https' --tlsv1.2 --retry 3 -o "$out" "$url"
    fi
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

printf 'MarkStack macOS installer\n'
printf '  Release:     %s (%s)\n' "$VERSION" "$ARCH"
printf '  Archive URL: %s\n' "$archive_url"
printf '  Checksums:   %s\n' "$sums_url"
printf '  Destination: %s/MarkStack.app\n' "$DEST"

if [[ "$DRY_RUN" == 1 ]]; then
    printf '[dry-run] Would download, verify SHA-256 (and Ed25519 if public key provided), extract, clear quarantine, verify ad-hoc signature, and install.\n'
    exit 0
fi

workdir="$(mktemp -d "${TMPDIR:-/tmp}/markstack-install.XXXXXX")"
trap 'rm -rf -- "$workdir"' EXIT

printf '[1/4] Downloading archive and SHA256SUMS...\n'
fetch_url "$archive_url" "$workdir/$archive_name"
fetch_url "$sums_url" "$workdir/SHA256SUMS"

printf '[2/4] Verifying SHA-256 checksum...\n'
# Match bare filename, ./filename (written by build-update-feed.sh), *filename, or *./filename.
expected="$(awk -v name="$archive_name" '
    {
        target = $2
        sub(/^\*/, "", target)
        sub(/^\.\//, "", target)
        if (target == name) { print $1; exit }
    }
' "$workdir/SHA256SUMS")"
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
printf '  SHA-256 OK: %s\n' "$actual_lc"

if [[ -n "$PUBLIC_KEY" ]]; then
    printf '[2b/4] Verifying Ed25519 signature on latest.json...\n'
    fetch_url "${base_url}/latest.json" "$workdir/latest.json"
    fetch_url "${base_url}/latest.json.sig" "$workdir/latest.json.sig"
    if ! verify_ed25519_rfc8032 "$PUBLIC_KEY" "$workdir/latest.json" "$workdir/latest.json.sig"; then
        printf 'error: Ed25519 signature verification failed for latest.json!\n' >&2
        exit 1
    fi
    if ! grep -qi "$actual_lc" "$workdir/latest.json"; then
        printf 'error: archive SHA-256 %s is not listed in Ed25519-signed latest.json\n' "$actual_lc" >&2
        exit 1
    fi
    printf '  Ed25519 feed signature & asset digest OK.\n'
fi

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
