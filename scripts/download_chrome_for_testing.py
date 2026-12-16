"""Install a current official Chrome for Testing binary for opt-in CI smokes."""

import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
from urllib.parse import urlparse
from urllib.request import urlopen
from zipfile import ZipFile


VERSIONS = "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json"


def browser_platform():
    machine = platform.machine().lower()
    if sys.platform == "darwin":
        if machine in ("arm64", "aarch64"):
            return "mac-arm64"
        if machine in ("x86_64", "amd64"):
            return "mac-x64"
    if sys.platform == "win32":
        if machine in ("amd64", "x86_64"):
            return "win64"
        if machine in ("x86", "i386", "i686"):
            return "win32"
    if sys.platform == "linux":
        if machine in ("arm64", "aarch64"):
            return "linux-arm64"
        if machine in ("x86_64", "amd64"):
            return "linux64"
    raise RuntimeError(f"Unsupported CI platform: {sys.platform}/{machine}")


def main():
    target = browser_platform()
    with urlopen(VERSIONS, timeout=60) as response:
        stable = json.load(response)["channels"]["Stable"]
    matches = [item["url"] for item in stable["downloads"]["chrome"] if item["platform"] == target]
    if len(matches) != 1:
        raise RuntimeError(f"Expected one Stable Chrome URL for {target}, found {len(matches)}")
    url = matches[0]
    parsed = urlparse(url)
    if parsed.scheme != "https" or parsed.netloc != "storage.googleapis.com" or not parsed.path.startswith("/chrome-for-testing-public/"):
        raise RuntimeError(f"Unexpected Chrome for Testing download URL: {url}")

    temporary = Path(os.environ["RUNNER_TEMP"])
    archive = temporary / "dexo-chrome-for-testing.zip"
    destination = temporary / "dexo-chrome-for-testing"
    destination.mkdir(exist_ok=True)
    print(f"Downloading Chrome for Testing {stable['version']} for {target} from {url}", flush=True)
    with urlopen(url, timeout=120) as response, archive.open("wb") as output:
        shutil.copyfileobj(response, output)
    if sys.platform == "win32":
        with ZipFile(archive) as source:
            source.extractall(destination)
    else:
        subprocess.run(["unzip", "-q", str(archive), "-d", str(destination)], check=True)

    if target.startswith("mac-"):
        executable = destination / f"chrome-{target}" / "Google Chrome for Testing.app" / "Contents" / "MacOS" / "Google Chrome for Testing"
    elif target.startswith("win"):
        executable = destination / f"chrome-{target}" / "chrome.exe"
    else:
        executable = destination / f"chrome-{target}" / "chrome"
    if not executable.is_file():
        raise RuntimeError(f"Chrome executable was not found: {executable}")
    if sys.platform != "win32" and not os.access(executable, os.X_OK):
        raise RuntimeError(f"Chrome executable is not executable: {executable}")
    print(f"Chrome for Testing: {executable}")
    with Path(os.environ["GITHUB_ENV"]).open("a", encoding="utf-8") as environment:
        environment.write(f"CHROME_FOR_TESTING={executable}\n")


if __name__ == "__main__":
    main()
