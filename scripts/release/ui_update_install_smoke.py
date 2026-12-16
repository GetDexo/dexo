#!/usr/bin/env python3
"""Opt-in, disposable service/UI update handoff against a public release.

Run from the repository root. Builds this checkout as an older versioned
release, installs it in a temporary home, and updates through the real local
HTTP endpoint. Requires Go, Python 3.10+, and access to GitHub releases.
"""

import argparse
from datetime import datetime, timedelta, timezone
import http.server
import json
import os
from pathlib import Path
import platform
import socket
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import urllib.error
import urllib.request
import zipfile

from public_upgrade_smoke import receipt, run, version


ORIGIN = "http://127.0.0.1:39009"
PAYLOAD = bytes(range(256)) * 32768


class SlowFixture(http.server.BaseHTTPRequestHandler):
    release = threading.Event()

    def log_message(self, *_args):
        pass

    def respond(self, body):
        byte_range = self.headers.get("Range", "")
        start = 0
        end = len(PAYLOAD) - 1
        if byte_range:
            if not byte_range.startswith("bytes=") or "-" not in byte_range:
                self.send_error(416)
                return
            first_text, last_text = byte_range.split("=", 1)[1].split("-", 1)
            start = int(first_text)
            if last_text:
                end = int(last_text)
            if start > end or end >= len(PAYLOAD):
                self.send_error(416)
                return
        self.send_response(206 if byte_range else 200)
        self.send_header("Content-Length", str(end - start + 1))
        self.send_header("Accept-Ranges", "bytes")
        self.send_header("ETag", '"ui-update-fixture"')
        if byte_range:
            self.send_header("Content-Range", f"bytes {start}-{end}/{len(PAYLOAD)}")
        self.end_headers()
        if not body:
            return
        try:
            first = min(start + 32768, end + 1)
            self.wfile.write(PAYLOAD[start:first])
            self.wfile.flush()
            if first <= end and not self.release.wait(120):
                return
            self.wfile.write(PAYLOAD[first:end + 1])
        except (BrokenPipeError, ConnectionResetError):
            pass

    def do_HEAD(self):
        self.respond(False)

    def do_GET(self):
        self.respond(True)


def request(token, method, path, body=None):
    headers = {"Authorization": "Bearer " + token, "Origin": ORIGIN}
    data = None if body is None else json.dumps(body).encode()
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(ORIGIN + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=150) as response:
        return json.load(response)


def wait_until(label, read, seconds=90):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            value = read()
            if value:
                return value
        except (OSError, urllib.error.URLError, json.JSONDecodeError):
            pass
        time.sleep(.1)
    raise TimeoutError(f"timed out waiting for {label}")


def build_bundle(root, old, system, arch):
    output = root / "build"
    result = subprocess.run(["go", "run", "./scripts/release", "-version", old,
                             "-targets", f"{system}/{arch}", "-out", str(output)],
                            capture_output=True, text=True, timeout=300)
    if result.returncode:
        raise RuntimeError(f"build disposable release: {result.stdout}\n{result.stderr}")
    base = f"dexo-{old}-{system}-{arch}"
    archive = output / (base + (".zip" if system == "windows" else ".tar.gz"))
    if system == "windows":
        with zipfile.ZipFile(archive) as bundle:
            for entry in bundle.infolist():
                if not (output / entry.filename).resolve().is_relative_to(output.resolve()):
                    raise AssertionError(f"unsafe archive entry {entry.filename}")
            bundle.extractall(output)
    else:
        with tarfile.open(archive, "r:gz") as bundle:
            for entry in bundle.getmembers():
                if not (output / entry.name).resolve().is_relative_to(output.resolve()) or not (entry.isfile() or entry.isdir()):
                    raise AssertionError(f"unsafe archive entry {entry.name}")
            if sys.version_info >= (3, 12):
                bundle.extractall(output, filter="data")
            else:
                bundle.extractall(output)
    return output / base


def smoke(root, old):
    system = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}[platform.system()]
    arch = {"x86_64": "amd64", "AMD64": "amd64", "arm64": "arm64", "aarch64": "arm64"}[platform.machine()]
    suffix = ".exe" if system == "windows" else ""
    with socket.socket() as probe:
        if probe.connect_ex(("127.0.0.1", 39009)) == 0:
            raise RuntimeError("Dexo port 39009 is occupied; refusing to touch an existing service")
    bundle = build_bundle(root, old, system, arch)
    home = root / "home"
    home.mkdir()
    env = os.environ.copy()
    env.update(HOME=str(home), USERPROFILE=str(home), APPDATA=str(home / "AppData" / "Roaming"),
               LOCALAPPDATA=str(home / "AppData" / "Local"), XDG_CONFIG_HOME=str(home / ".config"),
               XDG_DATA_HOME=str(home / ".local" / "share"), XDG_CACHE_HOME=str(home / ".cache"),
               DEXO_HOME=str(home / ".dexo"))
    target = root / "installed"
    installer = bundle / ("dexo-install" + suffix)
    run(env, str(installer), "install", "-to", str(target))
    cli = target / ("dxo" + suffix)
    version(env, str(cli), old)
    receipt(env, str(installer), target, "ok")
    latest = json.loads(run(env, str(cli), "update", "check", "-json"))
    if latest["status"] != "update_available":
        raise AssertionError(f"expected a newer public release than {old}: {latest}")
    fixture = http.server.ThreadingHTTPServer(("127.0.0.1", 0), SlowFixture)
    threading.Thread(target=fixture.serve_forever, daemon=True).start()
    service = None
    try:
        service = subprocess.Popen([str(cli), "serve"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        token_path = home / ".dexo" / "token"
        token = wait_until("service token", lambda: token_path.read_text().strip() if token_path.exists() else None, 10)
        wait_until("authenticated service", lambda: request(token, "GET", "/v1/jobs") is not None, 10)
        output = root / "slow.bin"
        active = json.loads(run(env, str(cli), "add", "-json", "-o", str(output), "-parts", "1",
                                f"http://127.0.0.1:{fixture.server_port}/slow.bin"))
        future = (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat().replace("+00:00", "Z")
        queued = json.loads(run(env, str(cli), "add", "-json", "-o", str(root / "later.bin"),
                                "-not-before", future, f"http://127.0.0.1:{fixture.server_port}/later.bin"))
        try:
            wait_until("active job", lambda: request(token, "GET", "/v1/jobs/" + active["id"])["state"] == "running", 15)
        except TimeoutError as error:
            raise AssertionError(f"active job did not run: {request(token, 'GET', '/v1/jobs/' + active['id'])}") from error
        response = request(token, "POST", "/v1/update/install", {"version": latest["latest_version"]})
        result = Path(response["result_path"])
        if response["version"] != latest["latest_version"] or not result.is_relative_to(home):
            raise AssertionError(f"unexpected handoff response: {response}")
        service.wait(timeout=30)
        if service.returncode:
            raise AssertionError(f"service exited with {service.returncode}: {service.stderr.read().decode()}")
        wait_until("update result", lambda: result.read_text() if result.exists() else None, 90)
        if result.read_text() != "installed\n":
            raise AssertionError(f"update failed: {result.read_text()}")
        version(env, str(cli), latest["latest_version"])
        receipt(env, str(target / ("dexo-install" + suffix)), target, "ok")
        if token_path.read_text().strip() != token:
            raise AssertionError("service token changed across update")
        SlowFixture.release.set()
        service = subprocess.Popen([str(cli), "serve"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        wait_until("restarted service", lambda: request(token, "GET", "/v1/jobs") is not None, 10)
        if request(token, "GET", "/v1/jobs/" + queued["id"])["state"] != "queued":
            raise AssertionError("scheduled job was not preserved")
        wait_until("resumed download", lambda: request(token, "GET", "/v1/jobs/" + active["id"])["state"] == "completed", 45)
        if output.read_bytes() != PAYLOAD:
            raise AssertionError("resumed download bytes changed")
        request(token, "POST", "/v1/shutdown")
        service.wait(timeout=15)
        service = None
        print(f"PASS {system}/{arch}: HTTP update handoff, verified helper, receipt, token, and active/queued jobs")
    finally:
        SlowFixture.release.set()
        fixture.shutdown()
        fixture.server_close()
        if service is not None and service.poll() is None:
            service.terminate()
            service.wait(timeout=10)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--old-version", default="v0.2.13", help="version stamped on the disposable build")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="dexo-ui-update-smoke-") as temporary:
        smoke(Path(temporary), args.old_version)
