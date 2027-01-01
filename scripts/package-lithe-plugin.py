#!/usr/bin/env python3
"""Build the community plugin with Lithe Desktop 0.9.2's exact C headers."""

import argparse
import hashlib
import json
import os
import platform
import stat
import re
from pathlib import Path
import subprocess
import tempfile
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "build/lithe"
HEADERS = {
    "viva.h": (
        "Lithe-IDEA/viva/1738604c467cb891df93258a2bac585b72702685/capi/viva.h",
        "2d2aecb2bae0d71a8657feda4a51298832290fc41cacc7e893e793ed0fddfd13",
    ),
    "lithe_native.h": (
        "1lck/Lithe-IDEA/desktop-v0.9.2/desktop/internal/nativeplugin/lithe_native.h",
        "ebdffbd0c90d2f06043aedb067f1f702c148830ad0022e62e87c329c517d890b",
    ),
}


def digest(data):
    return hashlib.sha256(data).hexdigest()


def headers():
    dest = OUT / "headers"
    dest.mkdir(exist_ok=True)
    for name, (url, pin) in HEADERS.items():
        target = dest / name
        if target.is_symlink():
            raise ValueError("unexpected header link")
        if target.is_file() and digest(target.read_bytes()) == pin:
            continue
        with urllib.request.urlopen("https://raw.githubusercontent.com/" + url, timeout=45) as response:
            data = response.read(512 * 1024)
        if digest(data) != pin:
            raise ValueError("incompatible " + name)
        target.write_bytes(data)
    return dest


def binary(directory, output, env, *flags):
    ldflags = "-s -w"
    if env["GOOS"] == "linux" and "-buildmode=c-shared" in flags:
        # The external linker can retain cgo debug paths despite Go's -trimpath.
        ldflags += " -extldflags=-Wl,--strip-debug"
    subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                    "-ldflags=" + ldflags, *flags, "-o", str(output), "."],
                   check=True, cwd=ROOT / directory, env=env)
    if env["GOOS"] == "darwin" and platform.system() == "Darwin":
        subprocess.run(["codesign", "--force", "--sign", "-", str(output)], check=True)
    data = output.read_bytes()
    for path in (ROOT, Path.home()):
        if len(path.parts) > 1 and os.fsencode(path) in data:
            raise ValueError("local build path embedded in " + output.name)
    return data


def notices(env):
    # Collect the licenses of the backend's actual target-specific Go dependencies.
    # The SDK license lives above its Go module and is covered by the bundled Apache license.
    listing = subprocess.check_output(
        ["go", "list", "-mod=readonly", "-deps", "-f",
         "{{if .Module}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}", "."],
        text=True, cwd=ROOT / "cmd/markstack-lithe", env=env)
    notices = [(ROOT / "plugin/lithe/NOTICE").read_bytes()]
    for line in sorted(set(listing.splitlines())):
        if not line or line.startswith(("markstack", "github.com/Lithe-IDEA/")):
            continue
        name, version, directory = line.split(" ", 2)
        notices.append(f"{name} {version}".encode())
        notices.append((Path(directory) / "LICENSE").read_bytes())
        for extra in ("NOTICE", "THIRD_PARTY_NOTICES.md"):
            if (Path(directory) / extra).is_file():
                notices.append((Path(directory) / extra).read_bytes())
    for cwd in [ROOT, ROOT / "cmd/markstack-lithe"]:
        goroot = subprocess.check_output(["go", "env", "GOROOT"], cwd=cwd, env=env, text=True).strip()
        license_text = (Path(goroot) / "LICENSE").read_bytes()
        if license_text not in notices:
            notices.append(license_text)
    return b"\n\n".join(notices)


def template(official=False):
    name = "plugin.json.official.in" if official else "plugin.json.in"
    return json.loads((ROOT / "plugin/lithe" / name).read_text(encoding="utf8"))


def output_dir(official):
    return OUT / "pre-sign" if official else OUT


def verify(archive, official=False):
    archive = Path(archive)
    checksum = Path(str(archive) + ".sha256")
    if archive.stat().st_size > 64 << 20:
        raise ValueError("unexpected archive size")
    if checksum.is_file():
        expected_hash = checksum.read_text(encoding="ascii").split()
        if not expected_hash or digest(archive.read_bytes()) != expected_hash[0]:
            raise ValueError("archive checksum mismatch")
    with zipfile.ZipFile(archive) as z:
        paths = z.namelist()
        manifests = [name for name in paths if name.endswith("/plugin.json")]
        if (len(manifests) != 1 or len(set(paths)) != len(paths)
                or z.getinfo(manifests[0]).file_size > 65536):
            raise ValueError("expected a single plugin")
        manifest = json.loads(z.read(manifests[0]))
        prefix = manifest["id"] + "/"
        view = manifest["ui"]["toolWindows"][0]["nativeView"]
        program = manifest["backend"]["launch"]["path"]
        expected = template(official)
        if program not in ("bin/backend", "bin/backend.exe") or not re.fullmatch(
                r"lib/[a-zA-Z0-9_-]+\.(dylib|dll|so)", view["library"]):
            raise ValueError("unexpected program path")
        expected["backend"]["launch"]["path"] = program
        expected["ui"]["toolWindows"][0]["nativeView"].update(
            library=view["library"], sha256=view["sha256"])
        expected["ui"]["customEditors"][0]["nativeView"].update(
            library=view["library"], sha256=view["sha256"])
        if manifest != expected or any(
                not stat.S_ISREG(entry.external_attr >> 16) or entry.file_size > 64 << 20
                for entry in z.infolist()):
            raise ValueError("unexpected manifest or package resource")
        files = {"plugin.json", view["library"], program, "icons/markstack.svg", "LICENSE", "NOTICE"}
        if {prefix + name for name in files} != set(paths):
            raise ValueError("unexpected archive paths")
        if digest(z.read(prefix + view["library"])) != view["sha256"]:
            raise ValueError("native library pin mismatch")
        if not ((z.getinfo(prefix + program).external_attr >> 16) & 0o111) or z.testzip() is not None:
            raise ValueError("invalid backend or checksum")


def package(target, arch, official=False):
    suffix = {"darwin": "dylib", "linux": "so", "windows": "dll"}[target]
    exe = "backend.exe" if target == "windows" else "backend"
    manifest = template(official)
    tag = "x64" if arch == "amd64" else arch
    name = f"markstack-lithe-{manifest['version']}-{target}-{tag}.zip"
    output = output_dir(official)
    output.mkdir(parents=True, exist_ok=True)
    inc = headers()
    env = dict(os.environ, GOOS=target, GOARCH=arch, GOWORK="off", CGO_ENABLED="0")
    with tempfile.TemporaryDirectory(dir=output) as work:
        stage = Path(work)
        backend = binary("cmd/markstack-lithe", stage / exe, env)
        notice = notices(env)
        env["CGO_ENABLED"] = "1"
        env["CGO_CFLAGS"] = f'"-I{inc.as_posix()}" ' + env.get("CGO_CFLAGS", "")
        if target == "darwin":
            env["MACOSX_DEPLOYMENT_TARGET"] = "13.0"
        library = binary("plugin/lithe/nativeview", stage / ("markstack." + suffix),
                         env, "-tags=litheplugin", "-buildmode=c-shared")
        view = manifest["ui"]["toolWindows"][0]["nativeView"]
        view.update(library="lib/markstack." + suffix, sha256=digest(library))
        manifest["ui"]["customEditors"][0]["nativeView"].update(view)
        manifest["backend"]["launch"]["path"] = "bin/" + exe
        files = {
            "plugin.json": json.dumps(manifest, indent=2).encode(),
            "icons/markstack.svg": (ROOT / "assets/markstack-mark.svg").read_bytes(),
            "LICENSE": (ROOT / "LICENSE").read_bytes(),
            "NOTICE": notice,
            "bin/" + exe: backend,
            view["library"]: library,
        }
        with zipfile.ZipFile(stage / name, "w", compression=zipfile.ZIP_DEFLATED) as z:
            for file, data in files.items():
                entry = zipfile.ZipInfo(manifest["id"] + "/" + file)
                entry.create_system = 3
                entry.external_attr = (0o100755 if file.startswith(("lib/", "bin/")) else 0o100644) << 16
                z.writestr(entry, data, compress_type=zipfile.ZIP_DEFLATED)
        verify(stage / name, official=official)
        result = output / name
        (stage / name).replace(result)
        checksum = digest(result.read_bytes()) + "  " + name + "\n"
        (output / (name + ".sha256")).write_text(checksum, encoding="ascii")
        print(result)
        print(checksum, end="")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--os", choices=["darwin", "linux", "windows"])
    parser.add_argument("--arch", choices=["arm64", "amd64"])
    parser.add_argument("--verify", type=Path)
    parser.add_argument("--official", action="store_true",
                        help="use the publisherPackage manifest for Lithe's official bundled release")
    args = parser.parse_args()
    if args.verify:
        verify(args.verify, official=args.official)
    else:
        system, cpu = subprocess.check_output(["go", "env", "GOOS", "GOARCH"], cwd=ROOT, text=True).split()
        package(args.os or system, args.arch or cpu, args.official)
