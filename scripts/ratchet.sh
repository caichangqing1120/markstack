#!/usr/bin/env bash
set -euo pipefail

# Enforces non-increasing god-object metrics, repository-wide file line budgets,
# shell size budgets, and new-file line limits in cmd/markstack and internal/*.
ROOT="$(cd "$(dirname -- "$0")/.." && pwd)"
exec go run "$ROOT/scripts/ratchet.go" \
    -root "$ROOT" \
    -dir "$ROOT/cmd/markstack" \
    -limits "$ROOT/scripts/ratchet.json" \
    "$@"
