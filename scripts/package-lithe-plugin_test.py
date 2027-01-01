"""Run with python3 scripts/package-lithe-plugin_test.py."""
import importlib.util
from pathlib import Path
import json
import tempfile
import unittest
from unittest import mock
import subprocess
import zipfile

spec = importlib.util.spec_from_file_location("pack", Path(__file__).with_name("package-lithe-plugin.py"))
pack = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pack)


class PackageTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.archive = Path(tmp.name) / "plugin.zip"
        self.manifest = json.loads((pack.ROOT / "plugin/lithe/plugin.json.in").read_text())
        self.prefix = self.manifest["id"] + "/"
        self.manifest["backend"]["launch"]["path"] = "bin/backend"
        self.view = self.manifest["ui"]["toolWindows"][0]["nativeView"]
        self.view.update(library="lib/test.so", sha256=pack.digest(b"panel"))

        self.manifest["ui"]["customEditors"][0]["nativeView"].update(self.view)

    def test_same_native_editor_for_both_entry_points(self):
        for official in (False, True):
            m = pack.template(official)
            editor, = m["ui"]["customEditors"]
            self.assertEqual(editor["id"], m["id"] + ".markdown")
            self.assertEqual(editor["files"], ["*.md", "*.markdown"])
            self.assertIn("onView:" + editor["id"], m["activationEvents"])
            self.assertIn("views.refresh", m["permissions"])
        self.manifest["ui"]["customEditors"][0]["nativeView"]["sha256"] = "0"*64
        self.write()
        with self.assertRaises(ValueError):
            pack.verify(self.archive)

    def write(self, extra=None):
        with zipfile.ZipFile(self.archive, "w") as z:
            for name in ["plugin.json","icons/markstack.svg","lib/test.so","bin/backend","LICENSE","NOTICE"]:
                item = zipfile.ZipInfo(self.prefix + name)
                item.external_attr = (0o100755 if name.startswith(("lib/", "bin/")) else 0o100644) << 16
                z.writestr(item, json.dumps(self.manifest) if name == "plugin.json" else b"panel")
            if extra:
                z.writestr(extra, b"{}")

    def test_failed_workbench_build_never_loads_old_zip(self):
        harness = importlib.util.spec_from_file_location("harness", Path(__file__).with_name("test-lithe-workbench.py"))
        runner = importlib.util.module_from_spec(harness)
        harness.loader.exec_module(runner)
        desktop = self.archive.parent
        marker = desktop / "internal/workbench/app_test.go"
        marker.parent.mkdir(parents=True)
        marker.touch()
        with mock.patch.object(subprocess, "check_output", return_value="darwin arm64"), \
             mock.patch.object(subprocess, "run", side_effect=subprocess.CalledProcessError(1, "build")) as call:
            with self.assertRaises(subprocess.CalledProcessError):
                runner.run(desktop)
        call.assert_called_once()
        command = call.call_args.args[0]
        self.assertIn(str(pack.ROOT / "scripts/package-lithe-plugin.py"), command)
        self.assertNotIn("--verify", command)
        self.assertTrue(call.call_args.kwargs["check"])

    def test_exact_files_and_digest(self):
        self.write()
        pack.verify(self.archive)
        self.view["sha256"] = "0"*64
        self.write()
        with self.assertRaises(ValueError):
            pack.verify(self.archive)

    def test_verify_full_archive_when_checksum_is_present(self):
        self.write()
        Path(str(self.archive) + ".sha256").write_text("0" * 64 + "  plugin.zip\n")
        with self.assertRaises(ValueError):
            pack.verify(self.archive)

    def test_rejects_extra_resources_and_permissions(self):
        self.write("extra/plugin.json")
        with self.assertRaises(ValueError):
            pack.verify(self.archive)

    def test_official_template_requires_publisher_package(self):
        official = pack.template(True)
        community = pack.template(False)
        self.assertEqual(official["vendor"]["signatureRequirement"], "publisherPackage")
        self.assertEqual(community["vendor"]["signatureRequirement"], "none")
        self.assertNotEqual(official, community)
        self.manifest["permissions"].append("workspace.files.write")
        self.write()
        with self.assertRaises(ValueError):
            pack.verify(self.archive)

    def test_verify_accepts_official_manifest(self):
        official = pack.template(True)
        official["backend"]["launch"]["path"] = "bin/backend"
        official["ui"]["toolWindows"][0]["nativeView"].update(
            library="lib/test.so", sha256=pack.digest(b"panel"))
        official["ui"]["customEditors"][0]["nativeView"].update(official["ui"]["toolWindows"][0]["nativeView"])
        with zipfile.ZipFile(self.archive, "w") as z:
            for name in ["plugin.json", "icons/markstack.svg", "lib/test.so", "bin/backend", "LICENSE", "NOTICE"]:
                item = zipfile.ZipInfo(official["id"] + "/" + name)
                item.external_attr = (0o100755 if name.startswith(("lib/", "bin/")) else 0o100644) << 16
                z.writestr(item, json.dumps(official) if name == "plugin.json" else b"panel")
        with self.assertRaises(ValueError):
            pack.verify(self.archive)
        pack.verify(self.archive, official=True)

    def test_pre_sign_and_store_outputs_do_not_alias(self):
        self.assertNotEqual(pack.output_dir(True), pack.output_dir(False))
        self.assertEqual(pack.output_dir(False), pack.OUT)
        self.write()
        with self.assertRaises(ValueError):
            pack.verify(self.archive, official=True)


if __name__ == "__main__":
    unittest.main()
