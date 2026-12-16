#!/usr/bin/env python3
"""Verify a signed Dexo Safari app before distribution.

This checks the artifact supplied by the publisher; it never signs code or
reads a keychain. Passing does not replace App Store review or notarization.
"""

import argparse
import json
from pathlib import Path
import plistlib
import re
import subprocess
import sys


APP_ID = "net.getdexo.DexoSafari"
EXTENSION_ID = "net.getdexo.DexoSafariExtension"
GROUP_ID = "group.net.getdexo.safari"
TEAM_ID = re.compile(r"[A-Z0-9]{10}\Z")


class VerificationError(Exception):
    pass


def command(*args):
    try:
        result = subprocess.run(args, capture_output=True, check=False)
    except OSError as error:
        raise VerificationError(f"cannot run {args[0]}: {error}") from error
    if result.returncode:
        detail = result.stderr.decode(errors="replace").strip()
        raise VerificationError(f"{' '.join(map(str, args[:3]))} failed: {detail or result.returncode}")
    return result.stdout, result.stderr


def info(bundle):
    path = bundle / "Contents" / "Info.plist"
    try:
        with path.open("rb") as source:
            return plistlib.load(source)
    except (OSError, ValueError, plistlib.InvalidFileException) as error:
        raise VerificationError(f"invalid Info.plist in {bundle}: {error}") from error


def verify_web_manifest(extension, expected_version):
    resources = extension / "Contents" / "Resources"
    path = resources / "manifest.json"
    try:
        manifest = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as error:
        raise VerificationError(f"invalid Safari Web Extension manifest: {error}") from error
    if not isinstance(manifest, dict) or manifest.get("manifest_version") != 3:
        raise VerificationError("embedded Safari Web Extension is not Manifest V3")
    if manifest.get("version") != expected_version:
        raise VerificationError("Safari Web Extension manifest version differs from the signed app")
    for resource in ("background.js", "popup.html", "popup.js", "popup.css", "theme.js"):
        if not (resources / resource).is_file():
            raise VerificationError(f"Safari Web Extension is missing {resource}")


def signature(bundle, expected_team, run=command):
    run("codesign", "--verify", "--deep", "--strict", "--verbose=2", str(bundle))
    _, detail = run("codesign", "--display", "--verbose=4", str(bundle))
    match = re.search(rb"^TeamIdentifier=([^\r\n]+)$", detail, re.MULTILINE)
    actual_team = match.group(1).decode("ascii", errors="replace") if match else ""
    if actual_team != expected_team:
        raise VerificationError(f"{bundle.name} signing team is {actual_team or 'missing'}, expected {expected_team}")
    xml, _ = run("codesign", "--display", "--xml", "--entitlements", "-", str(bundle))
    try:
        entitlements = plistlib.loads(xml)
    except (ValueError, plistlib.InvalidFileException) as error:
        raise VerificationError(f"{bundle.name} has no readable signed entitlements") from error
    if not isinstance(entitlements, dict):
        raise VerificationError(f"{bundle.name} has invalid signed entitlements")
    return entitlements


def require_entitlements(bundle, entitlements, expected_team, bundle_id, group, *, app):
    required = {
        "com.apple.security.app-sandbox": True,
        "com.apple.security.network.client": True,
    }
    if app:
        required["com.apple.security.files.user-selected.read-only"] = True
    for key, value in required.items():
        if entitlements.get(key) is not value:
            raise VerificationError(f"{bundle.name} is missing signed entitlement {key}")
    groups = entitlements.get("com.apple.security.application-groups")
    if not isinstance(groups, list) or group not in groups:
        raise VerificationError(f"{bundle.name} is missing signed App Group {group}")
    if entitlements.get("com.apple.security.get-task-allow") is True:
        raise VerificationError(f"{bundle.name} retains development get-task-allow entitlement")
    for key in ("com.apple.application-identifier", "application-identifier"):
        if key in entitlements and entitlements[key] != f"{expected_team}.{bundle_id}":
            raise VerificationError(f"{bundle.name} has a mismatched signed application identifier")
    if "com.apple.developer.team-identifier" in entitlements and entitlements["com.apple.developer.team-identifier"] != expected_team:
        raise VerificationError(f"{bundle.name} has a mismatched signed team entitlement")


def verify(app_path, version, team, app_id=APP_ID, extension_id=EXTENSION_ID, group=GROUP_ID, run=command):
    app = Path(app_path)
    extension = app / "Contents" / "PlugIns" / "DexoSafariExtension.appex"
    if app.is_symlink() or extension.is_symlink() or not app.is_dir() or not extension.is_dir():
        raise VerificationError("provide an existing DexoSafari.app with an embedded extension, not a symlink")
    if not TEAM_ID.fullmatch(team):
        raise VerificationError("Apple Team ID must be exactly 10 uppercase letters or digits")
    expected_version = version.removeprefix("v")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", expected_version):
        raise VerificationError("version must look like v0.2.12")
    build_version = None
    for bundle, identifier in ((app, app_id), (extension, extension_id)):
        metadata = info(bundle)
        if metadata.get("CFBundleIdentifier") != identifier:
            raise VerificationError(f"{bundle.name} has unexpected bundle ID {metadata.get('CFBundleIdentifier')}")
        if metadata.get("CFBundleShortVersionString") != expected_version:
            raise VerificationError(f"{bundle.name} has unexpected version {metadata.get('CFBundleShortVersionString')}")
        transport = metadata.get("NSAppTransportSecurity")
        if not isinstance(transport, dict) or transport.get("NSAllowsLocalNetworking") is not True:
            raise VerificationError(f"{bundle.name} does not allow local service networking")
        if not metadata.get("CFBundleVersion"):
            raise VerificationError(f"{bundle.name} has no build version")
        if build_version is None:
            build_version = metadata["CFBundleVersion"]
        elif metadata["CFBundleVersion"] != build_version:
            raise VerificationError("Safari app and extension build versions differ")
        executable_name = metadata.get("CFBundleExecutable")
        executable = bundle / "Contents" / "MacOS" / executable_name if executable_name else None
        if executable is None or not executable.is_file():
            raise VerificationError(f"{bundle.name} has no executable")
        architectures, _ = run("lipo", "-archs", str(executable))
        if not {"arm64", "x86_64"}.issubset(set(architectures.decode().split())):
            raise VerificationError(f"{bundle.name} is not a universal arm64/x86_64 app")
        safari_extension = metadata.get("NSExtension")
        if bundle is extension and (not isinstance(safari_extension, dict) or safari_extension.get("NSExtensionPointIdentifier") != "com.apple.Safari.web-extension"):
            raise VerificationError("embedded extension is not a Safari Web Extension")
        if bundle is extension:
            verify_web_manifest(extension, expected_version)
        entitlements = signature(bundle, team, run)
        require_entitlements(bundle, entitlements, team, identifier, group, app=bundle is app)
    print(f"verified signed Safari app and extension: {expected_version}, Apple Team {team}")
    print("Signing preflight passed; App Store review or Developer ID notarization is still required.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("app", help="path to the signed DexoSafari.app")
    parser.add_argument("--version", required=True, help="expected release version, for example v0.2.12")
    parser.add_argument("--team-id", required=True, help="Apple Developer Team ID; never supply a private key")
    parser.add_argument("--app-id", default=APP_ID)
    parser.add_argument("--extension-id", default=EXTENSION_ID)
    parser.add_argument("--group", default=GROUP_ID)
    args = parser.parse_args()
    try:
        if sys.platform != "darwin":
            raise VerificationError("codesign verification requires macOS")
        verify(args.app, args.version, args.team_id, args.app_id, args.extension_id, args.group)
    except VerificationError as error:
        print(f"Safari signing verification failed: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
