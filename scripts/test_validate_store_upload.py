import json
from pathlib import Path
import shutil
import tempfile
import unittest
import zipfile

from package_extensions import ROOT, TARGETS, package, write_checksums
from validate_store_upload import verify


class StoreUploadPreflightTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.archives = self.root / "archives"
        self.assets = self.root / "assets"
        shutil.copytree(ROOT / "store" / "assets", self.assets)
        for source, name in TARGETS:
            package(ROOT / "extensions" / source, self.archives / name, "v0.2.12")
        write_checksums(self.archives)

    def test_exact_release_artifacts_and_artwork_pass(self):
        verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_wrong_release_version_even_with_updated_checksum(self):
        path = self.archives / "dexo-firefox.xpi"
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist()}
        manifest = json.loads(files["manifest.json"])
        manifest["version"] = "0.2.11"
        files["manifest.json"] = json.dumps(manifest).encode()
        with zipfile.ZipFile(path, "w") as archive:
            for name, data in files.items():
                archive.writestr(name, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "manifest version must be 0.2.12"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_archive_changed_after_checksum(self):
        with (self.archives / "dexo-firefox.xpi").open("ab") as archive:
            archive.write(b"one extra byte")
        with self.assertRaisesRegex(ValueError, "does not match the exact upload archives"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_changed_script_even_with_updated_checksum(self):
        path = self.archives / "dexo-firefox.xpi"
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist()}
        files["background.js"] += b"\nconsole.log('unexpected upload edit');\n"
        with zipfile.ZipFile(path, "w") as archive:
            for name, data in files.items():
                archive.writestr(name, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "upload archive differs from packaged repository source"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_new_permission_even_with_updated_checksum(self):
        path = self.archives / "dexo-firefox.xpi"
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist()}
        manifest = json.loads(files["manifest.json"])
        manifest["permissions"].append("cookies")
        files["manifest.json"] = json.dumps(manifest).encode()
        with zipfile.ZipFile(path, "w") as archive:
            for name, data in files.items():
                archive.writestr(name, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "required permissions changed"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_overlong_chrome_description_before_store_upload(self):
        for name in ("dexo-chrome.zip", "dexo-edge.zip"):
            path = self.archives / name
            with zipfile.ZipFile(path) as archive:
                files = {entry: archive.read(entry) for entry in archive.namelist()}
            manifest = json.loads(files["manifest.json"])
            manifest["description"] = "x" * 133
            files["manifest.json"] = json.dumps(manifest).encode()
            with zipfile.ZipFile(path, "w") as archive:
                for entry, data in files.items():
                    archive.writestr(entry, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "store description must be 1 to 132 characters"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_missing_popup_script_even_with_updated_checksum(self):
        path = self.archives / "dexo-firefox.xpi"
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist() if name != "popup.js"}
        with zipfile.ZipFile(path, "w") as archive:
            for name, data in files.items():
                archive.writestr(name, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "popup resource missing from archive: 'popup.js'"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_remote_popup_script_even_with_updated_checksum(self):
        path = self.archives / "dexo-firefox.xpi"
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist()}
        files["popup.html"] = files["popup.html"].replace(
            b'<script src="popup.js"></script>',
            b'<script src="https://example.com/popup.js"></script>',
        )
        with zipfile.ZipFile(path, "w") as archive:
            for name, data in files.items():
                archive.writestr(name, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "popup uses a nonlocal or unsafe resource"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_missing_popup_font_even_with_updated_checksum(self):
        path = self.archives / "dexo-firefox.xpi"
        missing = "fonts/manrope-latin.woff2"
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist() if name != missing}
        with zipfile.ZipFile(path, "w") as archive:
            for name, data in files.items():
                archive.writestr(name, data)
        write_checksums(self.archives)
        with self.assertRaisesRegex(ValueError, "popup resource missing from archive"):
            verify(self.archives, "v0.2.12", self.assets)

    def test_rejects_corrupt_listing_screenshot(self):
        screenshot = self.assets / "chrome-extension-popup-1280x800.png"
        screenshot.write_bytes(screenshot.read_bytes()[:-8])
        with self.assertRaisesRegex(ValueError, "incomplete PNG"):
            verify(self.archives, "v0.2.12", self.assets)


if __name__ == "__main__":
    unittest.main()
