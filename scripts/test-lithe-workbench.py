#!/usr/bin/env python3
"""Rebuild the plugin and exercise its ZIP through a Lithe Desktop workbench.

Run with the desktop project's normal Core cgo include and link flags.
Only use this harness on trusted source. It grants install and native load
consent in a disposable test profile and never launches the installed IDE.
"""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def run(desktop):
    desktop = desktop.resolve()
    if not (desktop / "internal/workbench/app_test.go").is_file():
        raise SystemExit("Pass the desktop/ directory of the Lithe checkout.")
    osname, arch = subprocess.check_output(["go", "env", "GOHOSTOS", "GOHOSTARCH"],
                                          text=True, cwd=ROOT).split()
    arch = "x64" if arch == "amd64" else arch
    manifest = json.loads((ROOT / "plugin/lithe/plugin.json.in").read_text(encoding="utf8"))
    archive = ROOT / "build/lithe" / f"markstack-lithe-{manifest['version']}-{osname}-{arch}.zip"
    # Keep the workbench Core flags out of the plugin. A failed build
    # must stop here, even if a previous ZIP exists at the same path.
    builder = [sys.executable, str(ROOT / "scripts/package-lithe-plugin.py")]
    build_env = os.environ.copy()
    for key in ("CGO_CFLAGS", "CGO_LDFLAGS", "GOOS", "GOARCH"):
        build_env.pop(key, None)
    subprocess.run(builder, check=True, cwd=ROOT, env=build_env)
    subprocess.run([*builder, "--verify", str(archive)], check=True, cwd=ROOT)
    overlay = {"Replace": {
        str(desktop / "internal/workbench" / ("markstack_" + file.name)): str(file)
        for file in (ROOT / "plugin/lithe/hosttest").glob("*_test.go")
    }}
    with tempfile.TemporaryDirectory() as tmp:
        configuration = Path(tmp) / "overlay.json"
        configuration.write_text(json.dumps(overlay), encoding="utf8")
        env = dict(os.environ, GOWORK="off", MARKSTACK_LITHE_TEST_ARCHIVE=str(archive),
                   MARKSTACK_LITHE_TEST_README=str(ROOT / "README.zh-CN.md"),
                   MARKSTACK_RECOVERY_PATH=str(Path(tmp) / "recovery.json"),
                   MARKSTACK_SESSION_PATH=str(Path(tmp) / "session.json"))
        env.setdefault("GOMAXPROCS", "3")
        subprocess.run([
            "go", "test", "-mod=readonly", "-p=1", "-ldflags=-s -w",
            "-gcflags=github.com/1lck/Lithe-IDEA/desktop/internal/workbench=-l -N -dwarf=false -c=2",
            "-tags=vivahead,markstackintegration", "-overlay=" + str(configuration),
            "-count=1", "-run", "^TestMarkStack", "-timeout=120s", "-v", "./internal/workbench"
        ], check=True, cwd=desktop, env=env)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("desktop", type=Path)
    run(parser.parse_args().desktop)
