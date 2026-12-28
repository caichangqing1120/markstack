#!/usr/bin/env python3
"""Check declarative shortcuts. Focused controls are covered by the workbench tests."""
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
for name in ("plugin.json.in", "plugin.json.official.in"):
    text = (ROOT / "plugin/lithe" / name).read_text(encoding="utf8")
    manifest = json.loads(text)
    commands = manifest["ui"]["commands"]
    if len(commands) != 1 or commands[0]["placements"] != ["commandPalette", "toolbar", "menu"]:
        raise ValueError(f"Unexpected command placements in {name}")
    for field in ("keybindings", "keybinding", "shortcut", "when"):
        if f'"{field}"' in text.lower():
            raise ValueError(f"Unexpected {field} in {name}")
print("Both manifests declare no global keys. Run workbench tests for focused shortcuts.")
