#!/usr/bin/env python3
"""Render the canonical project privacy policy into the static website page.

The intentionally small Markdown subset fails on new syntax so policy edits do
not silently disappear from the public browser-store policy URL.
"""

from __future__ import annotations

import argparse
import html
import re
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
POLICY = ROOT / "PRIVACY.md"
PAGE = ROOT / "site/privacy/index.html"
START = "<!-- DEXO_POLICY_START -->"
END = "<!-- DEXO_POLICY_END -->"
INLINE = re.compile(r"(`[^`]+`|\[[^\]]+\]\([^)]+\))")


def inline(text: str) -> str:
    parts = []
    for token in INLINE.split(text):
        if not token:
            continue
        if token.startswith("`"):
            parts.append(f"<code>{html.escape(token[1:-1])}</code>")
        elif token.startswith("["):
            label, target = token[1:].split("](", 1)
            target = target[:-1]
            if not target.startswith(("https://", "http://")):
                if "/" in target or target not in {"SECURITY.md"}:
                    raise ValueError(f"unsupported relative policy link: {target}")
                target = f"https://github.com/GetDexo/dexo/blob/main/{target}"
            parts.append(f'<a href="{html.escape(target, quote=True)}">{html.escape(label)}</a>')
        else:
            if "`" in token or re.search(r"\[[^\]]*\]\(", token):
                raise ValueError(f"unsupported inline Markdown: {token}")
            parts.append(html.escape(token))
    return "".join(parts)


def render(markdown: str) -> str:
    blocks = [block.strip() for block in markdown.strip().split("\n\n") if block.strip()]
    if not blocks or blocks[0] != "# Dexo privacy":
        raise ValueError("expected canonical Dexo privacy title")
    lines = []
    for block in blocks[1:]:
        if block.startswith("## ") and "\n" not in block:
            lines.append(f"      <h2>{html.escape(block[3:])}</h2>")
        elif block.startswith(("#", "- ", "* ", ">", "```")) or "\n" in block:
            raise ValueError(f"unsupported policy Markdown block: {block[:50]}")
        else:
            lines.append(f"      <p>{inline(block)}</p>")
    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--check", action="store_true", help="fail if the HTML policy is stale")
    args = parser.parse_args()
    page = PAGE.read_text(encoding="utf-8")
    if page.count(START) != 1 or page.count(END) != 1:
        raise ValueError("privacy page must have one policy marker pair")
    before, rest = page.split(START, 1)
    _, after = rest.split(END, 1)
    updated = before + START + "\n" + render(POLICY.read_text(encoding="utf-8")) + "\n      " + END + after
    if args.check:
        if page != updated:
            print("site/privacy/index.html is out of sync; run python3 scripts/sync_privacy_page.py", file=sys.stderr)
            return 1
        print("website policy matches PRIVACY.md")
        return 0
    PAGE.write_text(updated, encoding="utf-8")
    print("updated site/privacy/index.html from PRIVACY.md")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
