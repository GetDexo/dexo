"""Reject a release tag that disagrees with Safari's source version values."""

import argparse
import json
import re
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]


def check(tag: str, root: Path = ROOT) -> None:
    match = re.fullmatch(r"v((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*))", tag)
    if not match:
        raise ValueError(f"release tag must be vMAJOR.MINOR.PATCH: {tag}")
    version = match.group(1)

    manifest = json.loads((root / "safari/Extension/Resources/manifest.json").read_text())
    if manifest.get("version") != version:
        raise ValueError(f"Safari manifest version {manifest.get('version')!r} != {version}")

    project = (root / "safari/project.yml").read_text()
    project_versions = re.findall(r"^\s*MARKETING_VERSION:\s*['\"]?([0-9.]+)['\"]?\s*$", project, re.MULTILINE)
    if project_versions != [version]:
        raise ValueError(f"Safari XcodeGen version values {project_versions!r} != [{version!r}]")

    pbx = (root / "safari/DexoSafari.xcodeproj/project.pbxproj").read_text()
    pbx_versions = re.findall(r"^\s*MARKETING_VERSION = ([0-9.]+);\s*$", pbx, re.MULTILINE)
    if len(pbx_versions) < 2 or any(value != version for value in pbx_versions):
        raise ValueError(f"Safari Xcode project version values {pbx_versions!r} do not all equal {version}")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("tag", help="release tag, for example v0.2.12")
    args = parser.parse_args()
    check(args.tag)
    print(f"Safari source versions match {args.tag}")


if __name__ == "__main__":
    main()
