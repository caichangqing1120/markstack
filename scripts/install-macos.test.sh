#!/usr/bin/env bash
# End-to-end test for scripts/install-macos.sh:
# verifies ./-prefixed SHA256SUMS (matching build-update-feed.sh), Go crypto/ed25519 -> installer
# RFC 8032 signature verification interoperability, fail-closed rejection on tampering,
# and bidirectional CNB <-> GitHub dual-source resolution and download fallback.
set -euo pipefail

root="$(cd -- "$(dirname -- "$0")/.." && pwd -P)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/markstack-installer-test.XXXXXX")"
trap 'rm -rf -- "$tmp"' EXIT

archive="markstack-1.2.0-darwin-arm64.zip"
printf 'fake-zip-payload-for-verify-test' > "$tmp/$archive"
digest="$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')"

# 1. Write SHA256SUMS using exact ./-prefix format produced by scripts/build-update-feed.sh!
printf '%s  ./%s\n' "$digest" "$archive" > "$tmp/SHA256SUMS"

cat > "$tmp/latest.json" <<EOF
{"latest":{"version":"1.2.0","assets":[{"name":"$archive","sha256":"$digest"}]}}
EOF

# 2. Sign latest.json with Go's standard crypto/ed25519 (matching Viva feed signing).
cat > "$tmp/sign_feed.go" <<'GO'
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
)

func main() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	msg, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	sig := ed25519.Sign(priv, msg)
	if err := os.WriteFile(os.Args[2], []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(os.Args[3], []byte(base64.StdEncoding.EncodeToString(pub)), 0o644); err != nil {
		panic(err)
	}
}
GO
go run "$tmp/sign_feed.go" "$tmp/latest.json" "$tmp/latest.json.sig" "$tmp/pub.b64"
pubkey="$(cat "$tmp/pub.b64")"

# Prepare clean copies of the valid signed release bundle before destructive tamper tests.
valid_bundle="$tmp/valid"
mkdir -p "$valid_bundle"
cp -- "$tmp/$archive" "$tmp/SHA256SUMS" "$tmp/latest.json" "$tmp/latest.json.sig" "$valid_bundle/"

# 3. Valid SHA256SUMS (with ./ prefix) + valid Ed25519 signature via --base-url must succeed.
MARKSTACK_TEST_ARCH=arm64 bash "$root/scripts/install-macos.sh" \
    --version v1.2.0 \
    --base-url "file://$tmp" \
    --public-key "$pubkey" \
    --verify-only >/dev/null

# 4. Tampered 1-bit flip in signature must fail closed under --base-url.
python3 - "$tmp/latest.json.sig" <<'PY'
import base64, sys
raw = bytearray(base64.b64decode(open(sys.argv[1]).read().strip()))
raw[0] ^= 1
open(sys.argv[1], "wb").write(base64.b64encode(bytes(raw)) + b"\n")
PY
if MARKSTACK_TEST_ARCH=arm64 bash "$root/scripts/install-macos.sh" \
    --version v1.2.0 \
    --base-url "file://$tmp" \
    --public-key "$pubkey" \
    --verify-only >/dev/null 2>&1; then
    printf 'FAIL: installer accepted forged Ed25519 signature\n' >&2
    exit 1
fi

# 5. Tampered archive bytes must fail closed under --base-url.
printf 'corrupted' >> "$tmp/$archive"
if MARKSTACK_TEST_ARCH=arm64 bash "$root/scripts/install-macos.sh" \
    --version v1.2.0 \
    --base-url "file://$tmp" \
    --verify-only >/dev/null 2>&1; then
    printf 'FAIL: installer accepted corrupted archive\n' >&2
    exit 1
fi

# 6. Dual-source test: --source cnb falls back automatically to github when CNB is unavailable.
gh_only="$tmp/dual-gh-only"
gh_latest_dir="$gh_only/github/caichangqing1120/markstack/releases/latest/download"
gh_rel_dir="$gh_only/github/caichangqing1120/markstack/releases/download/v1.2.0"
mkdir -p "$gh_latest_dir" "$gh_rel_dir"
cp -- "$valid_bundle/latest.json" "$gh_latest_dir/latest.json"
cp -- "$valid_bundle/$archive" "$valid_bundle/SHA256SUMS" "$valid_bundle/latest.json" "$valid_bundle/latest.json.sig" "$gh_rel_dir/"

out_cnb_to_gh="$(
    MARKSTACK_TEST_ARCH=arm64 \
    MARKSTACK_CNB_WEB_BASE="file://$gh_only/cnb-down" \
    MARKSTACK_GITHUB_WEB_BASE="file://$gh_only/github" \
    MARKSTACK_GITHUB_API_BASE="file://$gh_only/github-api-down" \
    bash "$root/scripts/install-macos.sh" \
        --source cnb \
        --public-key "$pubkey" \
        --verify-only 2>&1
)"
if [[ "$out_cnb_to_gh" != *'primary source "cnb" failed; automatically falling back to "github"'* ]]; then
    printf 'FAIL: expected --source cnb fallback notice to github, got:\n%s\n' "$out_cnb_to_gh" >&2
    exit 1
fi

# 7. Dual-source test: --source github (and --source auto under zh_CN / en_US) falls back to cnb when GitHub fails.
cnb_only="$tmp/dual-cnb-only"
cnb_latest_dir="$cnb_only/cnb/caichangqing1120/markstack/-/releases/latest/download"
cnb_rel_dir="$cnb_only/cnb/caichangqing1120/markstack/-/releases/download/v1.2.0"
mkdir -p "$cnb_latest_dir" "$cnb_rel_dir"
cp -- "$valid_bundle/latest.json" "$cnb_latest_dir/latest.json"
cp -- "$valid_bundle/$archive" "$valid_bundle/SHA256SUMS" "$valid_bundle/latest.json" "$valid_bundle/latest.json.sig" "$cnb_rel_dir/"

out_gh_to_cnb="$(
    MARKSTACK_TEST_ARCH=arm64 \
    MARKSTACK_CNB_WEB_BASE="file://$cnb_only/cnb" \
    MARKSTACK_GITHUB_WEB_BASE="file://$cnb_only/github-down" \
    MARKSTACK_GITHUB_API_BASE="file://$cnb_only/github-api-down" \
    bash "$root/scripts/install-macos.sh" \
        --source github \
        --public-key "$pubkey" \
        --verify-only 2>&1
)"
if [[ "$out_gh_to_cnb" != *'primary source "github" failed; automatically falling back to "cnb"'* ]]; then
    printf 'FAIL: expected --source github fallback notice to cnb, got:\n%s\n' "$out_gh_to_cnb" >&2
    exit 1
fi

# --source auto with zh_CN locale selects cnb directly without needing fallback when CNB is healthy.
out_auto_zh="$(
    LC_ALL=zh_CN.UTF-8 \
    MARKSTACK_TEST_ARCH=arm64 \
    MARKSTACK_CNB_WEB_BASE="file://$cnb_only/cnb" \
    MARKSTACK_GITHUB_WEB_BASE="file://$cnb_only/github-down" \
    MARKSTACK_GITHUB_API_BASE="file://$cnb_only/github-api-down" \
    bash "$root/scripts/install-macos.sh" \
        --source auto \
        --public-key "$pubkey" \
        --verify-only 2>&1
)"
if [[ "$out_auto_zh" == *'automatically falling back'* ]]; then
    printf 'FAIL: expected zh_CN --source auto to succeed directly on primary cnb source, got:\n%s\n' "$out_auto_zh" >&2
    exit 1
fi

# 8. Dual-source failure test: when BOTH cnb and github fail, installer must exit non-zero.
if MARKSTACK_TEST_ARCH=arm64 \
    MARKSTACK_CNB_WEB_BASE="file://$tmp/both-down/cnb" \
    MARKSTACK_GITHUB_WEB_BASE="file://$tmp/both-down/github" \
    MARKSTACK_GITHUB_API_BASE="file://$tmp/both-down/github-api" \
    bash "$root/scripts/install-macos.sh" \
        --source cnb \
        --public-key "$pubkey" \
        --verify-only >/dev/null 2>&1; then
    printf 'FAIL: installer succeeded when both CNB and GitHub sources failed\n' >&2
    exit 1
fi

printf 'install-macos.test.sh: OK\n'
