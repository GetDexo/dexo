#!/usr/bin/env python3
"""Opt-in end-to-end upgrade between two exact public portable releases."""

import argparse
import hashlib
import http.server
import json
import os
from pathlib import Path
import platform
import re
import socket
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import zipfile


def run(env, *args):
    result = subprocess.run(args, env=env, capture_output=True, text=True, timeout=180)
    if result.returncode:
        raise RuntimeError(f"{args!r}: {result.stdout}\n{result.stderr}")
    return result.stdout.strip()


def receipt(env, installer, target, want):
    report = json.loads(run(env, installer, "status", "-to", str(target), "-json"))
    state = report["files"]["state"]
    if state != want:
        raise AssertionError(f"installation state {state!r}, expected {want!r}: {report}")


def version(env, cli, want):
    actual = run(env, cli, "version")
    if actual != "dxo " + want:
        raise AssertionError(f"installed version {actual!r}, expected {want!r}")


def release_archive(root, release, system, arch):
    base = f"dexo-{release}-{system}-{arch}"
    name = base + (".zip" if system == "windows" else ".tar.gz")
    dest = root / release
    dest.mkdir()
    run(None, "gh", "release", "download", release, "-R", "GetDexo/dexo", "-p", name, "-p", "SHA256SUMS", "-D", str(dest))
    lines = (dest / "SHA256SUMS").read_text().splitlines()
    matches = [m.group(1) for line in lines if (m := re.fullmatch(r"([0-9a-fA-F]{64})\s+\*?" + re.escape(name), line))]
    if len(matches) != 1:
        raise AssertionError(f"exact checksum for {name} missing or duplicate")
    digest = hashlib.sha256((dest / name).read_bytes()).hexdigest()
    if digest.lower() != matches[0].lower():
        raise AssertionError(f"public archive checksum mismatch for {name}")
    unpacked = dest / base
    if system == "windows":
        with zipfile.ZipFile(dest / name) as archive:
            for entry in archive.infolist():
                path = (dest / entry.filename).resolve()
                if not path.is_relative_to(dest.resolve()):
                    raise AssertionError(f"unsafe archive entry {entry.filename}")
            archive.extractall(dest)
    else:
        with tarfile.open(dest / name, "r:gz") as archive:
            for entry in archive.getmembers():
                path = (dest / entry.name).resolve()
                if not path.is_relative_to(dest.resolve()) or not (entry.isfile() or entry.isdir()):
                    raise AssertionError(f"unsafe archive entry {entry.name}")
            if sys.version_info >= (3, 12):
                archive.extractall(dest, filter="data")
            else:
                archive.extractall(dest)
    if not unpacked.is_dir():
        raise AssertionError(f"archive does not contain {base}")
    return unpacked


class Fixture(http.server.BaseHTTPRequestHandler):
    payload = bytes(range(256)) * 1024

    def log_message(self, *_args):
        pass

    def respond(self, body):
        byte_range = self.headers.get("Range")
        start, end = 0, len(self.payload) - 1
        if byte_range:
            match = re.fullmatch(r"bytes=(\d+)-(\d*)", byte_range)
            if match:
                start = int(match.group(1))
                end = int(match.group(2)) if match.group(2) else end
                if start > end or end >= len(self.payload):
                    self.send_error(416)
                    return
        self.send_response(206 if byte_range else 200)
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("Content-Length", str(end - start + 1))
        self.send_header("ETag", '"public-upgrade-fixture"')
        self.send_header("Accept-Ranges", "bytes")
        if byte_range:
            self.send_header("Content-Range", f"bytes {start}-{end}/{len(self.payload)}")
        self.end_headers()
        if body:
            self.wfile.write(self.payload[start:end + 1])

    def do_HEAD(self):
        self.respond(False)

    def do_GET(self):
        self.respond(True)


def await_job(env, cli, job_id):
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        job = json.loads(run(env, cli, "inspect", job_id))
        if job["state"] == "completed":
            return job
        if job["state"] in ("failed", "canceled"):
            raise AssertionError(f"fixture job ended as {job}")
        time.sleep(.2)
    raise TimeoutError(f"fixture job {job_id} did not complete")


def smoke(root, old, new):
    system = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}[platform.system()]
    arch = {"x86_64": "amd64", "AMD64": "amd64", "arm64": "arm64", "aarch64": "arm64"}[platform.machine()]
    suffix = ".exe" if system == "windows" else ""
    with socket.socket() as probe:
        if probe.connect_ex(("127.0.0.1", 39009)) == 0:
            raise RuntimeError("Dexo port 39009 is occupied; refusing to touch an existing service")
    old_bundle = release_archive(root, old, system, arch)
    new_bundle = release_archive(root, new, system, arch)
    home = root / "home"
    home.mkdir()
    env = os.environ.copy()
    env.update(HOME=str(home), USERPROFILE=str(home), APPDATA=str(home / "AppData" / "Roaming"),
               LOCALAPPDATA=str(home / "AppData" / "Local"), XDG_CONFIG_HOME=str(home / ".config"),
               XDG_DATA_HOME=str(home / ".local" / "share"), XDG_CACHE_HOME=str(home / ".cache"),
               DEXO_HOME=str(home / ".dexo"))
    target = root / "installed"
    old_installer = old_bundle / ("dexo-install" + suffix)
    cli = target / ("dxo" + suffix)
    service_active = False
    try:
        run(env, str(old_installer), "install", "-to", str(target))
        version(env, str(cli), old)
        receipt(env, str(old_installer), target, "ok")
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            output = root / "fixture.bin"
            url = f"http://127.0.0.1:{server.server_port}/fixture.bin"
            added = json.loads(run(env, str(cli), "add", "-json", "-o", str(output), "-parts", "1", url))
            job_id = added["id"]
            service_active = True
            await_job(env, str(cli), job_id)
            if output.read_bytes() != Fixture.payload:
                raise AssertionError("old release downloaded wrong fixture bytes")
            run(env, str(cli), "shutdown")
            service_active = False
            check = json.loads(run(env, str(cli), "update", "check", "-json"))
            if check.get("status") != "update_available" or check.get("latest_version") != new:
                raise AssertionError(f"expected exact {new} public update: {check}")
            update_dir = root / "update"
            response = run(env, str(cli), "update", "install", "-dir", str(update_dir), "-to", str(target))
            match = re.search(r"(?m)^Check (.+) for the result\.$", response)
            if not match:
                raise AssertionError(f"missing update result path: {response}")
            result = Path(match.group(1))
            if not result.resolve().is_relative_to(update_dir.resolve()):
                raise AssertionError(f"unexpected update result path: {result}")
            deadline = time.monotonic() + 90
            while not result.exists() and time.monotonic() < deadline:
                time.sleep(.2)
            if result.read_text() != "installed\n":
                raise AssertionError(f"update result: {result.read_text()}")
            version(env, str(cli), new)
            receipt(env, str(target / ("dexo-install" + suffix)), target, "ok")
            if output.read_bytes() != Fixture.payload:
                raise AssertionError("upgrade changed completed download bytes")
            job = json.loads(run(env, str(cli), "inspect", job_id))
            service_active = True
            if job["state"] != "completed" or Path(job["output"]) != output:
                raise AssertionError(f"queue history did not survive upgrade: {job}")
            run(env, str(cli), "shutdown")
            service_active = False
            # Windows cannot unlink a running executable inside the target.
            run(env, str(new_bundle / ("dexo-install" + suffix)), "uninstall", "-to", str(target))
            receipt(env, str(old_installer), target, "not_installed")
            if output.read_bytes() != Fixture.payload:
                raise AssertionError("uninstall changed downloaded file")
            print(f"PASS {system}/{arch}: public {old} to {new}; fixture, queue history, receipt, uninstall")
        finally:
            server.shutdown()
            server.server_close()
    finally:
        if service_active and cli.exists():
            run(env, str(cli), "shutdown")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--from-version", default="v0.2.13")
    parser.add_argument("--to-version", default="v0.2.14")
    args = parser.parse_args()
    if args.from_version == args.to_version:
        parser.error("versions must differ")
    with tempfile.TemporaryDirectory(prefix="dexo-public-upgrade-") as temp:
        smoke(Path(temp), args.from_version, args.to_version)
