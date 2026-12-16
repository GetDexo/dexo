import hashlib
import io
import json
import tarfile
import tempfile
import unittest
import zipfile
from pathlib import Path

from update_package_manifests import ROOT, UNIX_ARCHES, WINDOWS_ARCHES, update


TAR_FILES = ("dxo", "dexo-desktop", "dexo-native-host", "dexo-host-install",
             "LICENSE", "README.md", "PRIVACY.md", "docs/INSTALL.md", "extensions/README.md")
ZIP_FILES = ("dxo.exe", "dexo-desktop.exe", "dexo-native-host.exe",
             "dexo-host-install.exe", "assets/Dexo.ico")


class UpdatePackageManifestsTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.release = self.root / "release"
        self.release.mkdir()
        self.formula = self.root / "dexo.rb"
        self.scoop = self.root / "dexo.json"
        self.formula.write_bytes((ROOT / "Formula/dexo.rb").read_bytes())
        self.scoop.write_bytes((ROOT / "packaging/scoop/dexo.json").read_bytes())
        self.version = "v9.8.7"
        sums = []
        for arch in UNIX_ARCHES:
            name = f"dexo-{self.version}-{arch}.tar.gz"
            with tarfile.open(self.release / name, "w:gz") as archive:
                for file in TAR_FILES:
                    content = file.encode()
                    item = tarfile.TarInfo(f"dexo-{self.version}-{arch}/{file}")
                    item.size = len(content)
                    archive.addfile(item, io.BytesIO(content))
            sums.append(f"{self._digest(self.release / name)}  {name}")
        for arch in WINDOWS_ARCHES.values():
            name = f"dexo-{self.version}-windows-{arch}.zip"
            with zipfile.ZipFile(self.release / name, "w") as archive:
                for file in ZIP_FILES:
                    archive.writestr(f"dexo-{self.version}-windows-{arch}/{file}", file)
            sums.append(f"{self._digest(self.release / name)}  {name}")
        (self.release / "SHA256SUMS").write_text("\n".join(sums) + "\n")

    @staticmethod
    def _digest(path):
        return hashlib.sha256(path.read_bytes()).hexdigest()

    def test_updates_both_and_is_idempotent(self):
        update(self.release, self.version, self.formula, self.scoop)
        formula = self.formula.read_text()
        manifest = json.loads(self.scoop.read_text())
        self.assertEqual(formula.count(f"/download/{self.version}/"), 4)
        self.assertEqual(manifest["version"], "9.8.7")
        self.assertEqual(manifest["architecture"]["arm64"]["hash"],
                         self._digest(self.release / f"dexo-{self.version}-windows-arm64.zip"))
        first = (self.formula.read_bytes(), self.scoop.read_bytes())
        update(self.release, self.version, self.formula, self.scoop)
        self.assertEqual((self.formula.read_bytes(), self.scoop.read_bytes()), first)

    def test_bad_checksum_does_not_change_either_output(self):
        archive = self.release / f"dexo-{self.version}-windows-amd64.zip"
        archive.write_bytes(archive.read_bytes() + b"changed")
        original = (self.formula.read_bytes(), self.scoop.read_bytes())
        with self.assertRaisesRegex(ValueError, "differs from SHA256SUMS"):
            update(self.release, self.version, self.formula, self.scoop)
        self.assertEqual((self.formula.read_bytes(), self.scoop.read_bytes()), original)

    def test_invalid_archive_structure_does_not_change_outputs(self):
        name = f"dexo-{self.version}-windows-amd64.zip"
        with zipfile.ZipFile(self.release / name, "w") as archive:
            archive.writestr("wrong-root/dxo.exe", "binary")
        sums = (self.release / "SHA256SUMS").read_text().splitlines()
        sums = [f"{self._digest(self.release / name)}  {name}" if line.endswith(name) else line
                for line in sums]
        (self.release / "SHA256SUMS").write_text("\n".join(sums) + "\n")
        original = (self.formula.read_bytes(), self.scoop.read_bytes())
        with self.assertRaisesRegex(ValueError, "missing release files"):
            update(self.release, self.version, self.formula, self.scoop)
        self.assertEqual((self.formula.read_bytes(), self.scoop.read_bytes()), original)


if __name__ == "__main__":
    unittest.main()
