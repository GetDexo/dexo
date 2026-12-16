#!/usr/bin/env python3
"""Refresh the Homebrew formula and Scoop manifest from verified release files."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
import tempfile
from pathlib import Path

from verify_homebrew_formula import verify as verify_formula
from verify_scoop_manifest import check as verify_scoop


ROOT = Path(__file__).resolve().parents[1]
BASE_URL = "https://github.com/GetDexo/dexo/releases/download"
UNIX_ARCHES = ("darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64")
WINDOWS_ARCHES = {"64bit": "amd64", "arm64": "arm64"}
PAIR = re.compile(r'^([ \t]*)url "([^"]+)"\n\1sha256 "([0-9a-f]{64})"$', re.M)
VERSION = re.compile(r"v[0-9]+\.[0-9]+\.[0-9]+")


def verified_hashes(release_dir: Path, version: str) -> dict[str, str]:
    checksum_path = release_dir / "SHA256SUMS"
    checksums: dict[str, str] = {}
    for line in checksum_path.read_text(encoding="utf-8").splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  ([A-Za-z0-9._-]+)", line)
        if not match:
            raise ValueError(f"malformed SHA256SUMS line: {line!r}")
        digest, name = match.groups()
        if name in checksums:
            raise ValueError(f"duplicate SHA256SUMS entry: {name}")
        checksums[name] = digest

    required = [f"dexo-{version}-{arch}.tar.gz" for arch in UNIX_ARCHES]
    required += [f"dexo-{version}-windows-{arch}.zip" for arch in WINDOWS_ARCHES.values()]
    for name in required:
        expected = checksums.get(name)
        if expected is None:
            raise ValueError(f"missing SHA256SUMS entry: {name}")
        digest = hashlib.sha256()
        with (release_dir / name).open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        if digest.hexdigest() != expected:
            raise ValueError(f"archive differs from SHA256SUMS: {name}")
    return checksums


def updated_formula(source: str, version: str, hashes: dict[str, str]) -> str:
    found: set[str] = set()
    old_versions: set[str] = set()

    def replace(match: re.Match[str]) -> str:
        indent, url, _ = match.groups()
        old = re.fullmatch(
            rf"{re.escape(BASE_URL)}/(v[0-9]+\.[0-9]+\.[0-9]+)/"
            r"dexo-v[0-9]+\.[0-9]+\.[0-9]+-(darwin-arm64|darwin-amd64|linux-arm64|linux-amd64)\.tar\.gz",
            url,
        )
        if old is None:
            raise ValueError(f"unexpected formula URL: {url}")
        old_versions.add(old.group(1))
        arch = old.group(2)
        if arch in found:
            raise ValueError(f"duplicate Homebrew architecture: {arch}")
        found.add(arch)
        name = f"dexo-{version}-{arch}.tar.gz"
        return f'{indent}url "{BASE_URL}/{version}/{name}"\n{indent}sha256 "{hashes[name]}"'

    output, count = PAIR.subn(replace, source)
    if count != len(UNIX_ARCHES) or found != set(UNIX_ARCHES) or len(old_versions) != 1:
        raise ValueError("formula must have one consistent URL/hash pair per supported architecture")
    return output


def updated_scoop(source: str, version: str, hashes: dict[str, str]) -> str:
    manifest = json.loads(source)
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", manifest["version"]):
        raise ValueError("Scoop template has an invalid version")
    if set(manifest["architecture"]) != set(WINDOWS_ARCHES):
        raise ValueError("Scoop template must provide exactly x64 and ARM64")
    manifest["version"] = version.removeprefix("v")
    for scoop_arch, archive_arch in WINDOWS_ARCHES.items():
        name = f"dexo-{version}-windows-{archive_arch}.zip"
        entry = manifest["architecture"][scoop_arch]
        entry["url"] = f"{BASE_URL}/{version}/{name}"
        entry["hash"] = hashes[name]
        entry["extract_dir"] = name.removesuffix(".zip")
    return json.dumps(manifest, indent=4, ensure_ascii=False) + "\n"


def update(release_dir: Path, version: str, formula: Path, scoop: Path) -> None:
    if not VERSION.fullmatch(version):
        raise ValueError("version must be a tag like v0.2.13")
    hashes = verified_hashes(release_dir, version)
    new_formula = updated_formula(formula.read_text(encoding="utf-8"), version, hashes)
    new_scoop = updated_scoop(scoop.read_text(encoding="utf-8"), version, hashes)

    # Validate the exact proposed content, including archive structure, before writing either file.
    with tempfile.TemporaryDirectory(prefix="dexo-package-manifests-") as temp:
        staged_formula = Path(temp) / "dexo.rb"
        staged_scoop = Path(temp) / "dexo.json"
        staged_formula.write_text(new_formula, encoding="utf-8")
        staged_scoop.write_text(new_scoop, encoding="utf-8")
        verify_formula(staged_formula, release_dir)
        verify_scoop(staged_scoop, release_dir)

    formula.write_text(new_formula, encoding="utf-8")
    scoop.write_text(new_scoop, encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True, help="published release tag, such as v0.2.13")
    parser.add_argument("--release-dir", type=Path, required=True,
                        help="directory with six portable archives and SHA256SUMS")
    parser.add_argument("--formula", type=Path, default=ROOT / "Formula/dexo.rb")
    parser.add_argument("--scoop", type=Path, default=ROOT / "packaging/scoop/dexo.json")
    args = parser.parse_args()
    try:
        update(args.release_dir, args.version, args.formula, args.scoop)
    except (OSError, KeyError, TypeError, ValueError, json.JSONDecodeError) as exc:
        print(f"Package manifest update failed: {exc}", file=sys.stderr)
        return 1
    print(f"Updated {args.formula} and {args.scoop} for {args.version}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
