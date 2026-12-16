import json
import tempfile
import unittest
from pathlib import Path

from check_safari_release_version import check


class SafariReleaseVersionTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        (self.root / "safari/Extension/Resources").mkdir(parents=True)
        (self.root / "safari/DexoSafari.xcodeproj").mkdir(parents=True)
        (self.root / "safari/Extension/Resources/manifest.json").write_text(json.dumps({"version": "0.2.13"}))
        (self.root / "safari/project.yml").write_text('    MARKETING_VERSION: "0.2.13"\n')
        (self.root / "safari/DexoSafari.xcodeproj/project.pbxproj").write_text(
            "MARKETING_VERSION = 0.2.13;\nMARKETING_VERSION = 0.2.13;\n"
        )

    def test_matching_versions(self):
        check("v0.2.13", self.root)

    def test_rejects_manifest_mismatch(self):
        (self.root / "safari/Extension/Resources/manifest.json").write_text(json.dumps({"version": "0.2.12"}))
        with self.assertRaisesRegex(ValueError, "manifest version"):
            check("v0.2.13", self.root)

    def test_rejects_xcodegen_mismatch(self):
        (self.root / "safari/project.yml").write_text('    MARKETING_VERSION: "0.2.12"\n')
        with self.assertRaisesRegex(ValueError, "XcodeGen version"):
            check("v0.2.13", self.root)

    def test_rejects_one_project_target_mismatch(self):
        (self.root / "safari/DexoSafari.xcodeproj/project.pbxproj").write_text(
            "MARKETING_VERSION = 0.2.13;\nMARKETING_VERSION = 0.2.12;\n"
        )
        with self.assertRaisesRegex(ValueError, "Xcode project version"):
            check("v0.2.13", self.root)

    def test_rejects_non_release_tag(self):
        with self.assertRaisesRegex(ValueError, "release tag"):
            check("v0.2.13-rc1", self.root)


if __name__ == "__main__":
    unittest.main()
