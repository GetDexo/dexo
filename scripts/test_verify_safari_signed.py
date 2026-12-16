import contextlib
import io
import json
from pathlib import Path
import plistlib
import tempfile
import unittest

from verify_safari_signed import VerificationError, verify


TEAM = "ABCDE12345"
GROUP = "group.net.getdexo.safari"


class SafariSigningPreflightTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.app = Path(self.temp.name) / "DexoSafari.app"
        self.extension = self.app / "Contents" / "PlugIns" / "DexoSafariExtension.appex"
        for bundle, identifier, executable in (
            (self.app, "net.getdexo.DexoSafari", "DexoSafari"),
            (self.extension, "net.getdexo.DexoSafariExtension", "DexoSafariExtension"),
        ):
            (bundle / "Contents" / "MacOS").mkdir(parents=True)
            (bundle / "Contents" / "MacOS" / executable).write_bytes(b"fixture")
            metadata = {
                "CFBundleIdentifier": identifier,
                "CFBundleShortVersionString": "0.2.12",
                "CFBundleVersion": "1",
                "CFBundleExecutable": executable,
                "NSAppTransportSecurity": {"NSAllowsLocalNetworking": True},
            }
            if bundle == self.extension:
                metadata["NSExtension"] = {"NSExtensionPointIdentifier": "com.apple.Safari.web-extension"}
                resources = bundle / "Contents" / "Resources"
                resources.mkdir()
                (resources / "manifest.json").write_text(json.dumps({"manifest_version": 3, "version": "0.2.12"}))
                for name in ("background.js", "popup.html", "popup.js", "popup.css", "theme.js"):
                    (resources / name).write_text("fixture")
            with (bundle / "Contents" / "Info.plist").open("wb") as output:
                plistlib.dump(metadata, output)
        self.entitlements = {
            "com.apple.security.app-sandbox": True,
            "com.apple.security.network.client": True,
            "com.apple.security.application-groups": [GROUP],
        }
        self.team = TEAM
        self.architectures = b"arm64 x86_64\n"

    def fake_codesign(self, *args):
        if args[0] == "lipo":
            return self.architectures, b""
        if "--verify" in args:
            return b"", b"valid on disk"
        if "--verbose=4" in args:
            return b"", f"TeamIdentifier={self.team}\n".encode()
        if "--entitlements" in args:
            entitlements = dict(self.entitlements)
            if str(args[-1]).endswith("DexoSafari.app"):
                entitlements["com.apple.security.files.user-selected.read-only"] = True
            return plistlib.dumps(entitlements), b""
        self.fail(f"unexpected codesign arguments: {args}")

    def test_signed_artifact_with_matching_team_and_groups_passes(self):
        with contextlib.redirect_stdout(io.StringIO()) as output:
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)
        self.assertIn("Signing preflight passed", output.getvalue())

    def test_ad_hoc_or_wrong_team_cannot_pass(self):
        self.team = "not set"
        with self.assertRaisesRegex(VerificationError, "signing team is not set"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)

    def test_missing_signed_app_group_cannot_pass(self):
        self.entitlements["com.apple.security.application-groups"] = []
        with self.assertRaisesRegex(VerificationError, "missing signed App Group"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)

    def test_debug_entitlement_cannot_pass(self):
        self.entitlements["com.apple.security.get-task-allow"] = True
        with self.assertRaisesRegex(VerificationError, "get-task-allow"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)

    def test_unexpected_bundle_version_cannot_pass(self):
        with self.assertRaisesRegex(VerificationError, "unexpected version"):
            verify(self.app, "v0.2.13", TEAM, run=self.fake_codesign)

    def test_single_architecture_cannot_pass(self):
        self.architectures = b"arm64\n"
        with self.assertRaisesRegex(VerificationError, "not a universal"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)

    def test_stale_web_manifest_version_cannot_pass(self):
        manifest = self.extension / "Contents" / "Resources" / "manifest.json"
        manifest.write_text(json.dumps({"manifest_version": 3, "version": "0.1.0"}))
        with self.assertRaisesRegex(VerificationError, "manifest version differs"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)

    def test_missing_web_resource_cannot_pass(self):
        (self.extension / "Contents" / "Resources" / "popup.js").unlink()
        with self.assertRaisesRegex(VerificationError, "missing popup.js"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)

    def test_missing_local_network_exception_cannot_pass(self):
        path = self.app / "Contents" / "Info.plist"
        with path.open("rb") as source:
            metadata = plistlib.load(source)
        metadata.pop("NSAppTransportSecurity")
        with path.open("wb") as output:
            plistlib.dump(metadata, output)
        with self.assertRaisesRegex(VerificationError, "local service networking"):
            verify(self.app, "v0.2.12", TEAM, run=self.fake_codesign)


if __name__ == "__main__":
    unittest.main()
