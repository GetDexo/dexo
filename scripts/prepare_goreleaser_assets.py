#!/usr/bin/env python3
"""Verify GoReleaser's ten desktop artifacts and write portable SHA256SUMS."""

import argparse
import hashlib
import json
import re
from pathlib import Path


TARGETS = (
    ("darwin", "amd64", "tar.gz"),
    ("darwin", "arm64", "tar.gz"),
    ("linux", "amd64", "tar.gz"),
    ("linux", "arm64", "tar.gz"),
    ("windows", "amd64", "zip"),
    ("windows", "arm64", "zip"),
)


def prepare(directory: Path, expected_tag: str = "") -> str:
    metadata = json.loads((directory / "metadata.json").read_text())
    if metadata.get("project_name") != "dexo":
        raise ValueError("GoReleaser metadata belongs to another project")
    version = metadata.get("version", "")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?", version):
        raise ValueError("invalid GoReleaser version")
    if expected_tag and (metadata.get("tag") != expected_tag or version != expected_tag.removeprefix("v")):
        raise ValueError("GoReleaser output does not match the release tag")

    archives = [f"dexo-v{version}-{os_name}-{arch}.{suffix}" for os_name, arch, suffix in TARGETS]
    packages = [f"dexo_{version}_linux_{arch}.{fmt}" for arch in ("amd64", "arm64") for fmt in ("deb", "rpm")]
    expected = set(archives + packages)
    hashes = {}
    for line in (directory / "GORELEASER_SHA256SUMS").read_text().splitlines():
        parts = line.split("  ", 1)
        if len(parts) != 2 or not re.fullmatch(r"[0-9a-f]{64}", parts[0]) or parts[1] in hashes:
            raise ValueError("invalid or duplicate GoReleaser checksum line")
        hashes[parts[1]] = parts[0]
    if set(hashes) != expected:
        raise ValueError(f"GoReleaser artifacts differ from expected set: {sorted(set(hashes) ^ expected)}")

    for name, digest in hashes.items():
        hasher = hashlib.sha256()
        with (directory / name).open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                hasher.update(chunk)
        if hasher.hexdigest() != digest:
            raise ValueError(f"GoReleaser checksum mismatch: {name}")

    (directory / "SHA256SUMS").write_text("".join(f"{hashes[name]}  {name}\n" for name in archives))
    return "v" + version


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=Path, default=Path("dist"))
    parser.add_argument("--version", default="", help="expected exact release tag")
    args = parser.parse_args()
    print("verified GoReleaser archives and Linux packages for", prepare(args.dist, args.version))
