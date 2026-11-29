#!/usr/bin/env python3
"""Download pinned Pimalaya CLI release binaries for the current GOOS/GOARCH.

Reads build/clis.lock.json, checks sha256 and size, and writes each
executable to internal/cli/bin/ for go:embed. Also builds the static cat
and writefile helpers into that directory. Does not vendor CLI source.
"""

from __future__ import annotations

import hashlib
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
LOCK = ROOT / "build" / "clis.lock.json"
BIN_DIR = ROOT / "internal" / "cli" / "bin"
CACHE = ROOT / "build" / "cache"
HELPERS = ("cat", "writefile")


def go_env(name: str, fallback: str) -> str:
    if os.environ.get(name):
        return os.environ[name]
    try:
        out = subprocess.check_output(["go", "env", name], text=True).strip()
    except (OSError, subprocess.CalledProcessError):
        return fallback
    return out or fallback


def target_triple() -> str:
    goos = go_env("GOOS", sys.platform)
    goarch = go_env("GOARCH", "")
    goarm = os.environ.get("GOARM", "7")
    table = {
        ("linux", "amd64"): "x86_64-linux",
        ("linux", "arm64"): "aarch64-linux",
        ("linux", "386"): "i686-linux",
        ("linux", "arm"): "armv6l-linux" if goarm == "6" else "armv7l-linux",
        ("darwin", "amd64"): "x86_64-darwin",
        ("darwin", "arm64"): "aarch64-darwin",
        ("windows", "amd64"): "x86_64-windows",
    }
    key = (goos, goarch)
    if key not in table:
        sys.exit(f"no pinned CLI target for GOOS={goos} GOARCH={goarch}")
    return table[key]


def fetch(url: str, dest: Path) -> None:
    req = urllib.request.Request(url, headers={"User-Agent": "mcpager-fetch"})
    with urllib.request.urlopen(req) as resp, dest.open("wb") as out:
        shutil.copyfileobj(resp, out)


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def extract_member(archive: Path, member: str, dest: Path) -> None:
    with tarfile.open(archive, "r:gz") as tar:
        info = tar.getmember(member)
        if not info.isfile():
            sys.exit(f"{archive.name}: {member} is not a file")
        src = tar.extractfile(info)
        if src is None:
            sys.exit(f"{archive.name}: cannot read {member}")
        tmp = dest.with_suffix(dest.suffix + ".partial")
        with src, tmp.open("wb") as out:
            shutil.copyfileobj(src, out)
        # The source tree may sit on a filesystem that rejects mode changes.
        # The server sets 0755 when it extracts the embedded bytes at startup.
        try:
            os.chmod(tmp, 0o755)
        except OSError:
            pass
        tmp.replace(dest)


def main() -> None:
    embedded = ROOT / "internal" / "cli" / "lock" / "clis.lock.json"
    embedded.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(LOCK, embedded)
    lock = json.loads(LOCK.read_text())
    triple = target_triple()
    BIN_DIR.mkdir(parents=True, exist_ok=True)
    CACHE.mkdir(parents=True, exist_ok=True)
    print(f"target {triple}")
    for cli in lock["clis"]:
        name = cli["name"]
        asset = cli["targets"][triple]
        cached = CACHE / asset["asset"]
        if not cached.is_file() or sha256(cached) != asset["sha256"]:
            print(f"download {asset['url']}")
            with tempfile.NamedTemporaryFile(dir=CACHE, delete=False) as tmp:
                tmp_path = Path(tmp.name)
            try:
                fetch(asset["url"], tmp_path)
                got = sha256(tmp_path)
                size = tmp_path.stat().st_size
                if got != asset["sha256"] or size != asset["size"]:
                    sys.exit(
                        f"{asset['asset']}: sha256 {got} size {size}, "
                        f"want {asset['sha256']} size {asset['size']}"
                    )
                tmp_path.replace(cached)
            except Exception:
                tmp_path.unlink(missing_ok=True)
                raise
        else:
            print(f"cache hit {asset['asset']}")
        dest = BIN_DIR / name
        extract_member(cached, asset["member"], dest)
        print(f"extracted {asset['member']} -> {dest}")
    build_helpers()


def build_helpers() -> None:
    env = os.environ.copy()
    env["CGO_ENABLED"] = "0"
    for name in HELPERS:
        dest = BIN_DIR / name
        print(f"build {name}")
        subprocess.check_call(
            [
                "go",
                "build",
                "-trimpath",
                "-ldflags",
                "-s -w",
                "-o",
                str(dest),
                f"./cmd/{name}",
            ],
            cwd=ROOT,
            env=env,
        )
        print(f"built {dest}")


if __name__ == "__main__":
    main()
