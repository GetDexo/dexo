#!/usr/bin/env python3
"""Match Chocolatey and WinGet package metadata to a downloaded release installer."""

import argparse
import hashlib
import re
import xml.etree.ElementTree as ET
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]


def verify(release: Path, version: str) -> None:
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("expected a stable release tag")
    number = version[1:]
    installer = f"dexo-{version}-windows-amd64-setup-unsigned.exe"
    url = f"https://github.com/GetDexo/dexo/releases/download/{version}/{installer}"
    lines = (release / "INSTALLER_SHA256SUMS").read_text().splitlines()
    if len(lines) != 1:
        raise ValueError("expected one Windows installer checksum")
    match = re.fullmatch(r"([0-9a-f]{64})  ([A-Za-z0-9._-]+)", lines[0])
    if match is None or match.group(2) != installer:
        raise ValueError("installer checksum line does not match release")
    digest = hashlib.sha256((release / installer).read_bytes()).hexdigest()
    if digest != match.group(1):
        raise ValueError("Windows installer differs from checksum manifest")

    winget = ROOT / "packaging/winget/manifests/g/GetDexo/Dexo" / number
    version_manifest = (winget / "GetDexo.Dexo.yaml").read_text()
    installer_manifest = (winget / "GetDexo.Dexo.installer.yaml").read_text()
    locale_manifest = (winget / "GetDexo.Dexo.locale.en-US.yaml").read_text()
    for content in (version_manifest, installer_manifest, locale_manifest):
        if f"PackageIdentifier: GetDexo.Dexo\n" not in content or f"PackageVersion: {number}\n" not in content:
            raise ValueError("WinGet identity or version differs")
    if f"InstallerUrl: {url}\n" not in installer_manifest:
        raise ValueError("WinGet installer URL differs")
    if f"InstallerSha256: {digest.upper()}\n" not in installer_manifest:
        raise ValueError("WinGet installer digest differs")
    if "InstallerType: nullsoft\n" not in installer_manifest or "Scope: user\n" not in installer_manifest:
        raise ValueError("WinGet installer type or scope differs")
    if "InstallerSwitches:\n  Silent: /S\n  SilentWithProgress: /S\n" not in installer_manifest:
        raise ValueError("WinGet silent install switches differ")
    if f"DisplayVersion: {version}\n" not in installer_manifest:
        raise ValueError("WinGet Apps and Features version differs")

    nuspec = ET.parse(ROOT / "packaging/chocolatey/dexo.nuspec").getroot()
    ns = {"n": "http://schemas.microsoft.com/packaging/2015/06/nuspec.xsd"}
    if nuspec.findtext("n:metadata/n:id", namespaces=ns) != "dexo" or nuspec.findtext("n:metadata/n:version", namespaces=ns) != number:
        raise ValueError("Chocolatey package identity or version differs")
    install_script = (ROOT / "packaging/chocolatey/tools/chocolateyInstall.ps1").read_text()
    if f"url64bit       = '{url}'" not in install_script:
        raise ValueError("Chocolatey installer URL differs")
    if f"checksum64     = '{digest}'" not in install_script or "checksumType64 = 'sha256'" not in install_script:
        raise ValueError("Chocolatey installer digest differs")
    if "silentArgs     = '/S'" not in install_script:
        raise ValueError("Chocolatey silent install switch differs")
    print(f"verified Chocolatey and WinGet metadata for {version} ({digest})")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--release-dir", type=Path, required=True)
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    verify(args.release_dir, args.version)
