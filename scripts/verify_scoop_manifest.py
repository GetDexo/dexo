#!/usr/bin/env python3
"""Check the pinned Scoop manifest against release ZIPs and SHA256SUMS."""

import argparse
import hashlib
import json
import re
import sys
import zipfile
from pathlib import Path
from urllib.parse import urlparse


ARCHES = {"64bit": "amd64", "arm64": "arm64"}
REQUIRED = {
    "dxo.exe",
    "dexo-desktop.exe",
    "dexo-native-host.exe",
    "dexo-host-install.exe",
    "assets/Dexo.ico",
}
RELEASE_BASE = "https://github.com/GetDexo/dexo/releases/download/"


def check(manifest_path: Path, release_dir: Path) -> None:
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    version = manifest["version"]
    if not re.fullmatch(r"\d+\.\d+\.\d+", version):
        raise ValueError(f"invalid manifest version: {version!r}")
    if set(manifest["architecture"]) != set(ARCHES):
        raise ValueError("manifest must provide exactly x64 and ARM64 Windows archives")

    checksum_file = release_dir / "SHA256SUMS"
    release_hashes = {}
    for line in checksum_file.read_text(encoding="utf-8").splitlines():
        digest, name = line.split(maxsplit=1)
        release_hashes[name.lstrip("*")] = digest.lower()

    for scoop_arch, archive_arch in ARCHES.items():
        entry = manifest["architecture"][scoop_arch]
        name = f"dexo-v{version}-windows-{archive_arch}.zip"
        expected_url = f"{RELEASE_BASE}v{version}/{name}"
        expected_root = name.removesuffix(".zip")
        if entry["url"] != expected_url or urlparse(entry["url"]).scheme != "https":
            raise ValueError(f"{scoop_arch}: unexpected release URL")
        if entry["extract_dir"] != expected_root:
            raise ValueError(f"{scoop_arch}: extract_dir does not match ZIP root")
        archive = release_dir / name
        hasher = hashlib.sha256()
        with archive.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                hasher.update(chunk)
        digest = hasher.hexdigest()
        if digest != entry["hash"].lower() or digest != release_hashes.get(name):
            raise ValueError(f"{scoop_arch}: ZIP hash differs from manifest or SHA256SUMS")
        with zipfile.ZipFile(archive) as zf:
            members = set(zf.namelist())
            missing = {f"{expected_root}/{item}" for item in REQUIRED} - members
            if missing:
                raise ValueError(f"{scoop_arch}: missing release files: {sorted(missing)}")
        print(f"{scoop_arch}: {name} SHA-256 and contents OK")

    bins = set(manifest["bin"])
    if not {"dxo.exe", "dexo-host-install.exe"} <= bins:
        raise ValueError("manifest does not expose CLI and native-host setup commands")
    shortcut = manifest["shortcuts"]
    if ["dexo-desktop.exe", "Dexo", "", "assets\\Dexo.ico"] not in shortcut:
        raise ValueError("manifest lacks the desktop launcher shortcut or icon")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--release-dir", type=Path, required=True)
    parser.add_argument(
        "--manifest",
        type=Path,
        default=Path(__file__).resolve().parents[1] / "packaging/scoop/dexo.json",
    )
    args = parser.parse_args()
    try:
        check(args.manifest, args.release_dir)
    except (OSError, KeyError, ValueError, zipfile.BadZipFile) as exc:
        print(f"Scoop manifest check failed: {exc}", file=sys.stderr)
        return 1
    print("Scoop manifest matches both Windows release archives")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
