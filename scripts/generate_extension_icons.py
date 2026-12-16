#!/usr/bin/env python3
"""Generate Dexo's small, dependency-free PNG extension and store icons.

Run this after changing the geometric mark. The committed PNGs are the source
assets used by browser stores; builds never depend on this script running.
"""

import json
import struct
import zlib
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
BACKGROUND = (17, 37, 64, 255)
ARROW = (92, 223, 222, 255)
TRAY = (236, 247, 251, 255)


def chunk(kind: bytes, data: bytes) -> bytes:
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)


def png(size: int) -> bytes:
    scale = 4 if size <= 300 else 2
    raw = bytearray()
    for y in range(size):
        raw.append(0)
        for x in range(size):
            channels = [0, 0, 0, 0]
            for sy in range(scale):
                for sx in range(scale):
                    u = (x + (sx + .5) / scale) / size
                    v = (y + (sy + .5) / scale) / size
                    color = (0, 0, 0, 0)
                    # Rounded dark square, down arrow, and receiving tray.
                    if .05 <= u <= .95 and .05 <= v <= .95:
                        dx = max(.14 - u, 0, u - .86)
                        dy = max(.14 - v, 0, v - .86)
                        if dx * dx + dy * dy <= .09 * .09:
                            color = BACKGROUND
                    if (.44 <= u <= .56 and .23 <= v <= .56) or (
                        .35 <= v <= .65 and abs(u - .5) <= (v - .35) * .72
                    ):
                        color = ARROW
                    if (.25 <= u <= .75 and .72 <= v <= .79) or (
                        (.25 <= u <= .32 or .68 <= u <= .75) and .62 <= v <= .79
                    ):
                        color = TRAY
                    for index, value in enumerate(color):
                        channels[index] += value
            raw.extend(round(value / (scale * scale)) for value in channels)
    header = struct.pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b"")


def main() -> None:
    for directory in (
        ROOT / "extensions/chromium/icons",
        ROOT / "extensions/firefox/icons",
        ROOT / "safari/Extension/Resources/icons",
    ):
        directory.mkdir(parents=True, exist_ok=True)
        for size in (16, 32, 48, 128):
            (directory / f"dexo-{size}.png").write_bytes(png(size))
    directory = ROOT / "store/assets"
    directory.mkdir(parents=True, exist_ok=True)
    (directory / "dexo-300.png").write_bytes(png(300))
    app_icons = ROOT / "safari/App/Assets.xcassets/AppIcon.appiconset"
    app_icons.mkdir(parents=True, exist_ok=True)
    images = []
    for points in (16, 32, 128, 256, 512):
        for density in (1, 2):
            size = points * density
            filename = f"dexo-{size}.png"
            (app_icons / filename).write_bytes(png(size))
            images.append({"filename": filename, "idiom": "mac", "scale": f"{density}x", "size": f"{points}x{points}"})
    (app_icons / "Contents.json").write_text(
        json.dumps({"images": images, "info": {"author": "xcode", "version": 1}}, indent=2) + "\n",
        encoding="utf-8",
    )


if __name__ == "__main__":
    main()
