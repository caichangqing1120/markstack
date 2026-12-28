#!/usr/bin/env python3
"""Prepare a Lithe official defaultBundled plugin input directory.

The script builds the platform ZIP with the existing packager, copies the icon,
and emits the catalog entry consumed by Lithe's bundle-plugins command. Publisher
signing remains in Lithe's release pipeline because this repository does not own
its private key.
"""
from __future__ import annotations
import argparse, json, shutil, subprocess, sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "build/lithe/pre-sign"

def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--os", required=True, choices=["darwin", "linux", "windows"])
    ap.add_argument("--arch", required=True, choices=["arm64", "amd64"])
    ap.add_argument("--output", type=Path, required=True)
    args = ap.parse_args()
    subprocess.run([sys.executable, "-B", str(ROOT / "scripts/package-lithe-plugin.py"),
                    "--os", args.os, "--arch", args.arch, "--official"], check=True, cwd=ROOT)
    tag = "x64" if args.arch == "amd64" else args.arch
    entry = json.loads((ROOT / "plugin/lithe/official/catalog-entry.json").read_text())
    archive = OUT / f"markstack-lithe-{entry['version']}-{args.os}-{tag}.zip"
    target = args.output.resolve()
    package_dir = target / "markstack"
    package_dir.mkdir(parents=True, exist_ok=True)
    shutil.copy2(archive, package_dir / archive.name)
    shutil.copy2(ROOT / "assets/markstack-mark.svg", package_dir / "markstack.svg")
    entry["target"] = f"{args.os}-{args.arch}"
    entry["localArchive"] = f"markstack/{archive.name}"
    (target / "markstack-entry.json").write_text(json.dumps(entry, indent=2) + "\n")
    (target / "SIGNING-REQUIRED.txt").write_text(
        "This is an unsigned official-package input.\n"
        "Use the publisher signing pipeline on the\n"
        "extracted package directory, then rebuild the ZIP and bundled index.\n"
        "Do not ship this directory as a production bundled plugin.\n")
    print(target)
    print(target / "markstack-entry.json")

if __name__ == "__main__":
    main()
