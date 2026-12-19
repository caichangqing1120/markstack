#!/usr/bin/env bash
set -euo pipefail

# Enforces non-increasing god-object metrics in cmd/markstack via the
# cross-platform Go AST analyzer (fixed non-test *.go file set).
ROOT="$(cd "$(dirname -- "$0")/.." && pwd)"
exec go run "$ROOT/scripts/ratchet.go" \
    -dir "$ROOT/cmd/markstack" \
    -limits "$ROOT/scripts/ratchet.json"
