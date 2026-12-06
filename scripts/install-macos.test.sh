#!/usr/bin/env bash
# End-to-end test for scripts/install-macos.sh:
# verifies ./-prefixed SHA256SUMS (matching build-update-feed.sh), Go crypto/ed25519 -> installer
# RFC 8032 signature verification interoperability, and fail-closed rejection on tampering.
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
{"version":"1.2.0","assets":[{"name":"$archive","sha256":"$digest"}]}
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

# Valid SHA256SUMS (with ./ prefix) + valid Ed25519 signature must succeed.
MARKSTACK_TEST_ARCH=arm64 bash "$root/scripts/install-macos.sh" \
    --version v1.2.0 \
    --base-url "file://$tmp" \
    --public-key "$pubkey" \
    --verify-only >/dev/null

# Tampered 1-bit flip in signature must fail closed.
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

# Tampered archive bytes must fail closed.
printf 'corrupted' >> "$tmp/$archive"
if MARKSTACK_TEST_ARCH=arm64 bash "$root/scripts/install-macos.sh" \
    --version v1.2.0 \
    --base-url "file://$tmp" \
    --verify-only >/dev/null 2>&1; then
    printf 'FAIL: installer accepted corrupted archive\n' >&2
    exit 1
fi

printf 'install-macos.test.sh: OK\n'
