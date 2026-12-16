import hashlib
import json
from pathlib import Path
import tempfile
import unittest
import zipfile

from package_extensions import ROOT, TARGETS, package


class PackageTests(unittest.TestCase):
    def test_archives_have_valid_root_and_are_reproducible(self):
        with tempfile.TemporaryDirectory() as temp:
            for directory, name in TARGETS:
                source = ROOT / "extensions" / directory
                first = Path(temp) / "first" / name
                second = Path(temp) / "second" / name
                package(source, first)
                package(source, second)
                self.assertEqual(hashlib.sha256(first.read_bytes()).digest(), hashlib.sha256(second.read_bytes()).digest())
                with zipfile.ZipFile(first) as archive:
                    self.assertEqual(archive.namelist(), sorted(archive.namelist()))
                    self.assertTrue({"manifest.json", "background.js", "popup.html", "popup.css", "popup.js"}.issubset(archive.namelist()))
                    manifest = json.loads(archive.read("manifest.json"))
                    self.assertIn("nativeMessaging", manifest["permissions"])
                    self.assertNotIn("downloads", manifest["permissions"])
                    self.assertIn("downloads", manifest["optional_permissions"])
                    self.assertNotIn("cookies", manifest["permissions"])
                    self.assertNotIn("<all_urls>", manifest.get("host_permissions", []))


if __name__ == "__main__":
    unittest.main()
