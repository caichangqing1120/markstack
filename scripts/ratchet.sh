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

read -r FREE_FUNCS REMAINING_FIELDS SUBSYSTEM_FIELDS SUBSYSTEM_COUNT FLATTENED_FIELDS < <(node -e '
const fs = require("node:fs");
const path = require("node:path");
const dir = process.argv[1];
const files = fs.readdirSync(dir).filter(f => f.endsWith(".go") && !f.endsWith("_test.go")).sort();

function readBalanced(text, openIdx) {
  let depth = 0;
  for (let i = openIdx; i < text.length; i++) {
    const ch = text[i];
    if (ch === "(") depth++;
    else if (ch === ")") {
      depth--;
      if (depth === 0) return text.slice(openIdx + 1, i);
    }
  }
  return "";
}

const structs = new Map();
const subsystemStructs = new Set(["studioAux"]);
let freeFuncs = 0;

for (const file of files) {
  const text = fs.readFileSync(path.join(dir, file), "utf8");
  let curStruct = null;
  let fields = [];
  let braceDepth = 0;
  for (const line of text.split("\n")) {
    if (!curStruct) {
      const sl = line.match(/^type\s+([A-Za-z_][A-Za-z0-9_]*)\s+struct\s*\{([^}]*)\}\s*(?:\/\/.*)?$/);
      if (sl) {
        const inline = [];
        const body = sl[2].trim();
        if (body) {
          for (const part of body.split(";")) {
            const fm = part.trim().match(/^([A-Za-z_][A-Za-z0-9_]*(?:\s*,\s*[A-Za-z_][A-Za-z0-9_]*)*)\s+(.+)$/);
            if (fm) {
              for (const name of fm[1].split(",").map(s => s.trim())) inline.push({ name, type: fm[2].trim() });
            }
          }
        }
        structs.set(sl[1], inline);
        if (file === "model_subsystems.go") subsystemStructs.add(sl[1]);
        continue;
      }
      const m = line.match(/^type\s+([A-Za-z_][A-Za-z0-9_]*)\s+struct\s*\{\s*(?:\/\/.*)?$/);
      if (m) {
        curStruct = m[1];
        fields = [];
        braceDepth = 1;
        if (file === "model_subsystems.go") subsystemStructs.add(curStruct);
      }
      continue;
    }
    if (braceDepth === 1 && /^\}/.test(line)) {
      structs.set(curStruct, fields);
      curStruct = null;
      braceDepth = 0;
      continue;
    }
    const clean = line.replace(/\/\/.*$/, "");
    if (braceDepth === 1) {
      const stripped = clean.trim();
      const fm = stripped.match(/^([A-Za-z_][A-Za-z0-9_]*(?:\s*,\s*[A-Za-z_][A-Za-z0-9_]*)*)\s+(.+)$/);
      if (fm) {
        const names = fm[1].split(",").map(s => s.trim());
        const typeStr = fm[2].trim();
        for (const name of names) fields.push({ name, type: typeStr });
      }
    }
    for (const ch of clean) {
      if (ch === "{") braceDepth++;
      else if (ch === "}") braceDepth--;
    }
  }
  for (const m of text.matchAll(/^func\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:\[[^\]]*\]\s*)?\(/gm)) {
    const params = readBalanced(text, m.index + m[0].length - 1)
      .replace(/\/\/.*/g, "")
      .replace(/\/\*[\s\S]*?\*\//g, "");
    if (/\*model\b/.test(params)) freeFuncs++;
  }
}

const modelFields = structs.get("model") || [];
let subCount = 0;
let subFields = 0;
for (const fld of modelFields) {
  const tm = fld.type.match(/^\*?([A-Za-z_][A-Za-z0-9_]*)$/);
  if (tm && subsystemStructs.has(tm[1]) && structs.has(tm[1])) {
    subCount++;
    subFields += structs.get(tm[1]).length;
  }
}
const remaining = modelFields.length - subCount;
const flattened = remaining + subFields;
process.stdout.write(`${freeFuncs} ${remaining} ${subFields} ${subCount} ${flattened}\n`);
' "$ROOT/cmd/markstack")

TOTAL_ROUTINES=$((CUR_METHODS + FREE_FUNCS))
printf 'ratchet (info): func(*model) free functions %d (total *model routines %d), flattened subsystem fields %d (%d top-level + %d across %d subsystem structs)\n' \
    "$FREE_FUNCS" "$TOTAL_ROUTINES" "$FLATTENED_FIELDS" "$REMAINING_FIELDS" "$SUBSYSTEM_FIELDS" "$SUBSYSTEM_COUNT"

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
