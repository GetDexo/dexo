#!/usr/bin/env python3
"""Check the pinned Homebrew formula against the public release archives."""

from __future__ import annotations

import argparse
import hashlib
import re
import tarfile
from pathlib import Path


ARCHES = ("darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64")
REQUIRED = {"dxo", "dexo-desktop", "dexo-native-host", "dexo-host-install",
            "LICENSE", "README.md", "PRIVACY.md"}


def verify(formula: Path, release_dir: Path) -> None:
    source = formula.read_text()
    pairs = re.findall(r'^\s*url "([^"]+)"\s*\n\s*sha256 "([0-9a-f]{64})"$', source, re.M)
    if len(pairs) != len(ARCHES):
        raise ValueError(f"expected {len(ARCHES)} URL/hash pairs, found {len(pairs)}")
    version_match = re.search(r"/v([0-9]+\.[0-9]+\.[0-9]+)/dexo-v", pairs[0][0])
    if not version_match:
        raise ValueError("formula URLs have no pinned semantic version")
    version = version_match.group(1)

    expected = {}
    for url, digest in pairs:
        prefix = f"https://github.com/GetDexo/dexo/releases/download/v{version}/"
        if not url.startswith(prefix):
            raise ValueError(f"unexpected release URL: {url}")
        name = url.removeprefix(prefix)
        if name in expected:
            raise ValueError(f"duplicate release archive: {name}")
        expected[name] = digest

    expected_names = {f"dexo-v{version}-{arch}.tar.gz" for arch in ARCHES}
    if set(expected) != expected_names:
        raise ValueError(f"formula archive mismatch: {set(expected) ^ expected_names}")

    checksums = {}
    for line in (release_dir / "SHA256SUMS").read_text().splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  (.+)", line)
        if match:
            checksums[match.group(2)] = match.group(1)

    for name, digest in sorted(expected.items()):
        archive = release_dir / name
        hasher = hashlib.sha256()
        with archive.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                hasher.update(chunk)
        actual = hasher.hexdigest()
        if actual != digest or checksums.get(name) != digest:
            raise ValueError(f"SHA-256 mismatch for {name}")
        root = name.removesuffix(".tar.gz") + "/"
        with tarfile.open(archive, "r:gz") as tar:
            members = tar.getmembers()
            files = {m.name.removeprefix(root) for m in members if m.isfile()}
            if not all(m.name.startswith(root) for m in members):
                raise ValueError(f"unexpected archive root in {name}")
            if not REQUIRED.issubset(files):
                raise ValueError(f"missing required files in {name}: {REQUIRED - files}")
            if not any(path.startswith("docs/") for path in files):
                raise ValueError(f"missing documentation in {name}")
            if not any(path.startswith("extensions/") for path in files):
                raise ValueError(f"missing extension sources in {name}")
        print(f"OK {name}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--release-dir", type=Path, required=True)
    parser.add_argument("--formula", type=Path,
                        default=Path(__file__).resolve().parents[1] / "Formula/dexo.rb")
    args = parser.parse_args()
    verify(args.formula, args.release_dir)
