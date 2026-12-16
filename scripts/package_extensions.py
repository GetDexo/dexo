#!/usr/bin/env python3
"""Create reproducible, unsigned browser extension archives from the source trees."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import struct
from typing import Optional
import zipfile


ROOT = Path(__file__).resolve().parents[1]
TIMESTAMP = (2020, 1, 1, 0, 0, 0)
TARGETS = (
    ("chromium", "dexo-chrome.zip"),
    ("chromium", "dexo-edge.zip"),
    ("firefox", "dexo-firefox.xpi"),
)


def extension_version(tag: str) -> str:
    match = re.fullmatch(r"v?((?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))?)", tag)
    if not match or any(int(part) > 65535 for part in match.group(1).split(".")):
        raise ValueError(f"invalid browser extension version: {tag}")
    return match.group(1)


def package(source: Path, destination: Path, version: Optional[str] = None) -> None:
    manifest = json.loads((source / "manifest.json").read_text(encoding="utf-8"))
    if version is not None:
        manifest["version"] = extension_version(version)
    if manifest.get("manifest_version") != 3 or manifest.get("action", {}).get("default_popup") != "popup.html":
        raise ValueError(f"{source}: expected a Manifest V3 extension with popup.html")
    if set(manifest.get("icons", {})) != {"16", "32", "48", "128"}:
        raise ValueError(f"{source}: missing required PNG icon sizes")
    if source.name == "firefox":
        gecko = manifest.get("browser_specific_settings", {}).get("gecko", {})
        if not gecko.get("id") or gecko.get("data_collection_permissions", {}).get("required") != ["browsingActivity"]:
            raise ValueError(f"{source}: Firefox AMO identity or data disclosure missing")
    files = []
    for path in sorted(source.rglob("*")):
        if path.is_symlink():
            raise ValueError(f"{source}: symlink in extension source: {path}")
        if path.is_file() and not path.name.startswith("."):
            files.append(path)
    for dimension, name in manifest["icons"].items():
        path = source / name
        if path not in files or not name.startswith("icons/"):
            raise ValueError(f"{source}: icon {name} missing from package")
        data = path.read_bytes()
        if not data.startswith(b"\x89PNG\r\n\x1a\n") or len(data) < 24:
            raise ValueError(f"{source}: {name} is not a PNG")
        if struct.unpack(">II", data[16:24]) != (int(dimension), int(dimension)):
            raise ValueError(f"{source}: {name} has incorrect dimensions")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(destination, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for path in files:
            name = path.relative_to(source).as_posix()
            item = zipfile.ZipInfo(name, TIMESTAMP)
            item.compress_type = zipfile.ZIP_DEFLATED
            item.external_attr = 0o644 << 16
            data = (json.dumps(manifest, indent=2) + "\n").encode("utf-8") if name == "manifest.json" and version is not None else path.read_bytes()
            archive.writestr(item, data)


def write_checksums(output: Path) -> Path:
    lines = []
    for _, name in TARGETS:
        digest = hashlib.sha256((output / name).read_bytes()).hexdigest()
        lines.append(f"{digest}  {name}\n")
    path = output / "EXTENSION_SHA256SUMS"
    path.write_text("".join(lines), encoding="ascii")
    return path


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT / "dist" / "extensions")
    parser.add_argument("--version", help="release tag (for example v0.2.0); sets the packaged manifest version")
    args = parser.parse_args()
    if args.version is not None:
        extension_version(args.version)
    for directory, name in TARGETS:
        output = args.output / name
        package(ROOT / "extensions" / directory, output, args.version)
        print(output)
    print(write_checksums(args.output))


if __name__ == "__main__":
    main()
