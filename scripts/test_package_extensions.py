import hashlib
import json
from pathlib import Path
import tempfile
import unittest
import zipfile
import shutil

from package_extensions import ROOT, TARGETS, package
from generate_extension_icons import png


class PackageTests(unittest.TestCase):
    def test_committed_artwork_matches_generator(self):
        for directory in ("extensions/chromium", "extensions/firefox", "safari/Extension/Resources"):
            for size in (16, 32, 48, 128):
                self.assertEqual((ROOT / directory / "icons" / f"dexo-{size}.png").read_bytes(), png(size))
                self.assertEqual((ROOT / directory / "icons" / f"dexo-{size}-dark.png").read_bytes(), png(size, "dark"))
        self.assertEqual((ROOT / "store/assets/dexo-300.png").read_bytes(), png(300))
        self.assertEqual((ROOT / "store/assets/dexo-300-dark.png").read_bytes(), png(300, "dark"))
        for directory, name in (("site/assets", "dexo-icon"), ("internal/ui", "logo")):
            self.assertEqual((ROOT / directory / f"{name}.png").read_bytes(), png(300))
            self.assertEqual((ROOT / directory / f"{name}-dark.png").read_bytes(), png(300, "dark"))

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
                    self.assertTrue({"manifest.json", "background.js", "popup.html", "popup.css", "theme.js", "popup.js"}.issubset(archive.namelist()))
                    for font in ("manrope", "newsreader", "jetbrains-mono"):
                        self.assertIn(f"fonts/{font}-latin.woff2", archive.namelist())
                        self.assertIn(f"fonts/OFL-{font}.txt", archive.namelist())
                    manifest = json.loads(archive.read("manifest.json"))
                    self.assertIn("nativeMessaging", manifest["permissions"])
                    self.assertNotIn("downloads", manifest["permissions"])
                    self.assertIn("downloads", manifest["optional_permissions"])
                    self.assertNotIn("cookies", manifest["permissions"])
                    self.assertNotIn("<all_urls>", manifest.get("host_permissions", []))
                    for size, icon in manifest["icons"].items():
                        self.assertIn(icon, archive.namelist())
                    if directory == "firefox":
                        gecko = manifest["browser_specific_settings"]["gecko"]
                        self.assertEqual(gecko["data_collection_permissions"]["required"], ["browsingActivity"])
                        self.assertEqual(gecko["strict_min_version"], "140.0")

    def test_rejects_symlink_and_bad_icon(self):
        with tempfile.TemporaryDirectory() as temp:
            source = Path(temp) / "chromium"
            shutil.copytree(ROOT / "extensions/chromium", source)
            (source / "link").symlink_to("manifest.json")
            with self.assertRaisesRegex(ValueError, "symlink"):
                package(source, Path(temp) / "bad.zip")
            (source / "link").unlink()
            (source / "icons/dexo-128.png").write_bytes(b"not a png")
            with self.assertRaisesRegex(ValueError, "not a PNG"):
                package(source, Path(temp) / "bad.zip")


if __name__ == "__main__":
    unittest.main()
