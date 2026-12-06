#!/usr/bin/env bash
set -euo pipefail

# Enforces non-increasing god-object metrics in cmd/markstack (plan M26-F).
ROOT="$(cd "$(dirname -- "$0")/.." && pwd)"
LIMITS_FILE="$ROOT/scripts/ratchet.json"

read -r MAX_FIELDS MAX_METHODS < <(node -e '
const fs = require("node:fs");
const cfg = JSON.parse(fs.readFileSync(process.argv[1], "utf8"));
process.stdout.write(`${cfg.maxModelFields} ${cfg.maxModelMethods}\n`);
' "$LIMITS_FILE")

SRC_FILES=()
while IFS= read -r f; do
    SRC_FILES+=("$f")
done < <(find "$ROOT/cmd/markstack" -maxdepth 1 -name '*.go' ! -name '*_test.go' | sort)

CUR_FIELDS=$(awk '/^type model struct/,/^}/' "${SRC_FILES[@]}" | grep -cE '^[[:space:]]+[a-zA-Z_]+[[:space:]]' || true)
CUR_METHODS=$(grep -hoE '^func[[:space:]]*\([[:space:]]*[a-zA-Z_]+[[:space:]]+\*model[[:space:]]*\)' "${SRC_FILES[@]}" | wc -l | tr -d ' ')

printf 'ratchet: model fields %d/%d, *model methods %d/%d\n' "$CUR_FIELDS" "$MAX_FIELDS" "$CUR_METHODS" "$MAX_METHODS"

FAILED=0
if (( CUR_FIELDS > MAX_FIELDS )); then
    printf 'FAIL: model struct field count (%d) exceeds ratchet limit (%d)\n' "$CUR_FIELDS" "$MAX_FIELDS" >&2
    FAILED=1
fi
if (( CUR_METHODS > MAX_METHODS )); then
    printf 'FAIL: *model method count (%d) exceeds ratchet limit (%d)\n' "$CUR_METHODS" "$MAX_METHODS" >&2
    FAILED=1
fi
exit "$FAILED"
