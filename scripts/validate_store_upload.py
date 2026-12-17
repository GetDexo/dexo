#!/usr/bin/env python3
"""Check the exact unsigned browser archives and listing art before store upload."""

from __future__ import annotations

import argparse
import hashlib
from html.parser import HTMLParser
import json
from pathlib import Path, PurePosixPath
import re
import struct
import sys
import tempfile
import zipfile
import zlib

from package_extensions import ROOT, TARGETS, extension_version, package


SCREENSHOTS = {
    "chrome-extension-popup-1280x800.png": (1280, 800),
    "chrome-extension-popup-light-1280x800.png": (1280, 800),
    "chrome-collect-links-1280x800.png": (1280, 800),
    "chrome-dexo-queue-1280x800.png": (1280, 800),
    "firefox-extension-popup-1280x800.png": (1280, 800),
    "dexo-300.png": (300, 300),
    "dexo-300-dark.png": (300, 300),
}
REQUIRED_PERMISSIONS = {"activeTab", "contextMenus", "nativeMessaging", "scripting", "storage"}


class PopupResources(HTMLParser):
    def __init__(self) -> None:
        super().__init__()
        self.resources: list[str] = []
        self.inline_script = False

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        attributes = dict(attrs)
        if tag == "script":
            source = attributes.get("src")
            if source is None:
                self.inline_script = True
            else:
                self.resources.append(source)
        elif tag == "link" and attributes.get("rel") == "stylesheet":
            self.resources.append(attributes.get("href") or "")
        elif tag == "img":
            self.resources.append(attributes.get("src") or "")


def verify_local_resource(path: Path, name: str, names: set[str]) -> None:
    parts = name.split("/")
    if not name or name.startswith("/") or "\\" in name or any(part in ("", ".", "..") for part in parts) or ":" in parts[0] or "?" in name or "#" in name:
        raise ValueError(f"{path}: popup uses a nonlocal or unsafe resource {name!r}")
    if name not in names:
        raise ValueError(f"{path}: popup resource missing from archive: {name!r}")


def verify_popup(path: Path, archive: zipfile.ZipFile, names: set[str]) -> None:
    parser = PopupResources()
    parser.feed(archive.read("popup.html").decode("utf-8"))
    parser.close()
    if parser.inline_script:
        raise ValueError(f"{path}: popup includes inline script; review store code policy")
    for name in parser.resources:
        verify_local_resource(path, name, names)
        if name.endswith(".css"):
            css = archive.read(name).decode("utf-8")
            if re.search(r"@import\b", css, flags=re.IGNORECASE):
                raise ValueError(f"{path}: popup CSS imports another stylesheet; review store code policy")
            for match in re.finditer(r"url\(\s*['\"]?([^'\"\)]*)['\"]?\s*\)", css, flags=re.IGNORECASE):
                verify_local_resource(path, match.group(1), names)
    required = {"popup.css", "theme.js", "popup.js", "icons/dexo-32.png"}
    if not required.issubset(parser.resources):
        raise ValueError(f"{path}: popup omitted required UI resources: {sorted(required - set(parser.resources))}")


def png_size(path: Path) -> tuple[int, int]:
    """Validate a complete PNG and return its IHDR size without image libraries."""
    data = path.read_bytes()
    if not data.startswith(b"\x89PNG\r\n\x1a\n"):
        raise ValueError(f"{path}: invalid PNG signature")
    offset = 8
    dimensions = None
    ended = False
    while offset + 12 <= len(data):
        length = struct.unpack_from(">I", data, offset)[0]
        end = offset + 12 + length
        if end > len(data):
            raise ValueError(f"{path}: truncated PNG chunk")
        chunk_type = data[offset + 4:offset + 8]
        payload = data[offset + 8:offset + 8 + length]
        expected_crc = struct.unpack_from(">I", data, offset + 8 + length)[0]
        if zlib.crc32(chunk_type + payload) != expected_crc:
            raise ValueError(f"{path}: corrupt PNG chunk {chunk_type!r}")
        if offset == 8:
            if chunk_type != b"IHDR" or length != 13:
                raise ValueError(f"{path}: missing PNG IHDR")
            dimensions = struct.unpack_from(">II", payload)
            if not all(dimensions):
                raise ValueError(f"{path}: invalid PNG dimensions")
        if chunk_type == b"IEND":
            if length != 0 or end != len(data):
                raise ValueError(f"{path}: invalid PNG end")
            ended = True
            break
        offset = end
    if not ended or dimensions is None:
        raise ValueError(f"{path}: incomplete PNG")
    return dimensions


def verify_artwork(assets: Path) -> None:
    for name, expected in SCREENSHOTS.items():
        path = assets / name
        actual = png_size(path)
        if actual != expected:
            raise ValueError(f"{path}: expected {expected[0]}x{expected[1]}, got {actual[0]}x{actual[1]}")


def verify_archive(path: Path, version: str, target: str) -> bytes:
    blob = path.read_bytes()
    if target == "firefox" and len(blob) > 200 * 1024 * 1024:
        raise ValueError(f"{path}: exceeds AMO's 200 MB upload limit")
    with zipfile.ZipFile(path) as archive:
        names = archive.namelist()
        if len(names) != len(set(names)) or not names:
            raise ValueError(f"{path}: duplicate or empty archive entries")
        for name in names:
            posix = PurePosixPath(name)
            if name.startswith("/") or "\\" in name or any(part in ("", ".", "..") for part in name.split("/")) or posix.as_posix() != name:
                raise ValueError(f"{path}: unsafe archive entry {name!r}")
        bad = archive.testzip()
        if bad:
            raise ValueError(f"{path}: corrupt archive entry {bad!r}")
        if "manifest.json" not in names:
            raise ValueError(f"{path}: manifest.json must be at archive root")
        manifest = json.loads(archive.read("manifest.json"))
        if manifest.get("manifest_version") != 3 or manifest.get("version") != version:
            raise ValueError(f"{path}: manifest version must be {version} (Manifest V3)")
        name = manifest.get("name")
        description = manifest.get("description")
        if not isinstance(name, str) or not 1 <= len(name) <= 75:
            raise ValueError(f"{path}: store name must be 1 to 75 characters")
        if not isinstance(description, str) or not 1 <= len(description) <= 132:
            raise ValueError(f"{path}: store description must be 1 to 132 characters")
        if set(manifest.get("permissions", [])) != REQUIRED_PERMISSIONS:
            raise ValueError(f"{path}: required permissions changed; review store disclosures")
        if set(manifest.get("optional_permissions", [])) != {"downloads"}:
            raise ValueError(f"{path}: optional permissions changed; review store disclosures")
        if manifest.get("host_permissions"):
            raise ValueError(f"{path}: host permissions changed; review store disclosures")
        referenced = set(manifest.get("icons", {}).values())
        referenced.add(manifest.get("action", {}).get("default_popup"))
        background = manifest.get("background", {})
        if target == "firefox":
            referenced.update(background.get("scripts", []))
            gecko = manifest.get("browser_specific_settings", {}).get("gecko", {})
            if gecko.get("id") != "bridge@getdexo.net" or gecko.get("data_collection_permissions", {}).get("required") != ["browsingActivity"]:
                raise ValueError(f"{path}: Firefox identity or AMO data disclosure changed")
        else:
            referenced.add(background.get("service_worker"))
        if None in referenced or not referenced.issubset(set(names)):
            raise ValueError(f"{path}: missing manifest-referenced file(s): {sorted(repr(x) for x in referenced - set(names))}")
        if manifest.get("icons", {}).get("128") is None:
            raise ValueError(f"{path}: missing 128px store icon")
        verify_popup(path, archive, set(names))
        if target == "firefox" and not path.name.endswith(".xpi"):
            raise ValueError(f"{path}: Firefox upload must be an XPI")
    return blob


def verify_checksums(output: Path, blobs: dict[str, bytes]) -> None:
    checksums = output / "EXTENSION_SHA256SUMS"
    lines = checksums.read_text(encoding="ascii").splitlines()
    expected = [f"{hashlib.sha256(blobs[name]).hexdigest()}  {name}" for _, name in TARGETS]
    if lines != expected:
        raise ValueError(f"{checksums}: does not match the exact upload archives")


def verify_source_reproducibility(blobs: dict[str, bytes], tag: str) -> None:
    """Ensure the reviewed source, not just a rewritten checksum, produced each upload."""
    with tempfile.TemporaryDirectory(prefix="dexo-store-preflight-") as temporary:
        output = Path(temporary)
        for directory, name in TARGETS:
            rebuilt = output / name
            package(ROOT / "extensions" / directory, rebuilt, tag)
            if rebuilt.read_bytes() != blobs[name]:
                raise ValueError(f"{name}: upload archive differs from packaged repository source")


def verify(output: Path, tag: str, assets: Path) -> None:
    version = extension_version(tag)
    verify_artwork(assets)
    blobs = {name: verify_archive(output / name, version, "firefox" if directory == "firefox" else "chromium")
             for directory, name in TARGETS}
    if blobs["dexo-chrome.zip"] != blobs["dexo-edge.zip"]:
        raise ValueError("Chrome and Edge archives differ; review store-specific code and permissions")
    verify_checksums(output, blobs)
    verify_source_reproducibility(blobs, tag)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT / "dist" / "extensions", help="directory containing exact ZIP/XPI artifacts")
    parser.add_argument("--version", required=True, help="release tag used to package the extensions (e.g. v0.2.12)")
    parser.add_argument("--assets", type=Path, default=ROOT / "store" / "assets", help="listing screenshot/artwork directory")
    args = parser.parse_args()
    try:
        verify(args.output, args.version, args.assets)
    except (OSError, ValueError, zipfile.BadZipFile, json.JSONDecodeError) as error:
        print(f"Store upload preflight failed: {error}", file=sys.stderr)
        return 1
    print(f"Store upload preflight passed: {args.version}, Chrome/Edge/Firefox archives and listing artwork")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
