#!/usr/bin/env python3
"""Create reproducible, unsigned browser extension archives from the source trees."""

import argparse
import json
from pathlib import Path
import zipfile


ROOT = Path(__file__).resolve().parents[1]
TIMESTAMP = (2020, 1, 1, 0, 0, 0)
TARGETS = (
    ("chromium", "dexo-chrome.zip"),
    ("chromium", "dexo-edge.zip"),
    ("firefox", "dexo-firefox.xpi"),
)


def package(source: Path, destination: Path) -> None:
    manifest = json.loads((source / "manifest.json").read_text(encoding="utf-8"))
    if manifest.get("manifest_version") != 3 or manifest.get("action", {}).get("default_popup") != "popup.html":
        raise ValueError(f"{source}: expected a Manifest V3 extension with popup.html")
    files = sorted(path for path in source.rglob("*") if path.is_file() and not path.name.startswith("."))
    destination.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(destination, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for path in files:
            name = path.relative_to(source).as_posix()
            item = zipfile.ZipInfo(name, TIMESTAMP)
            item.compress_type = zipfile.ZIP_DEFLATED
            item.external_attr = 0o644 << 16
            archive.writestr(item, path.read_bytes())


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT / "dist" / "extensions")
    args = parser.parse_args()
    for directory, name in TARGETS:
        output = args.output / name
        package(ROOT / "extensions" / directory, output)
        print(output)


if __name__ == "__main__":
    main()
