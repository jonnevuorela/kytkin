#!/usr/bin/env python3
"""Validate a Decky plugin ZIP against Decky Loader v4.0.0 local-install rules.

Decky Loader's browser plugin expects:
  - exactly one top-level folder with plugin.json (one "/" before the name)
  - <folder>/package.json present (otherwise binary download step fails)
  - <folder>/main.py and <folder>/dist/index.js present

Reference: SteamDeckHomebrew/decky-loader v4.0.0 backend/decky_loader/browser.py
"""
import json
import os
import py_compile
import sys
import tempfile
import zipfile

EXPECTED_FOLDER = "kytkin"
REQUIRED = ("plugin.json", "main.py", "package.json", "dist/index.js")


def fail(msg: str) -> None:
    print(f"Decky ZIP INVALID: {msg}", file=sys.stderr)
    sys.exit(1)


def main() -> None:
    if len(sys.argv) != 2:
        fail("usage: check-decky-zip.py <zip>")
    zpath = sys.argv[1]
    if not os.path.isfile(zpath):
        fail(f"missing file {zpath}")

    with zipfile.ZipFile(zpath) as zf:
        names = zf.namelist()
        bad_crc = zf.testzip()
        if bad_crc:
            fail(f"corrupt entry {bad_crc}")

        for n in names:
            if n.startswith("./") or n.startswith("/") or ".." in n.split("/"):
                fail(f"unsafe zip entry {n!r}")

        # Exact rule from Decky Loader v4.0.0 browser.py: one top-level plugin.json.
        candidates = [n for n in names if n.endswith("/plugin.json") and n.count("/") == 1]
        if len(candidates) != 1:
            fail(f"expected exactly one <folder>/plugin.json, found {candidates}")
        if "plugin.json" in names:
            fail("plugin.json must not be at the ZIP root")
        folder = candidates[0].split("/")[0]
        if folder != EXPECTED_FOLDER:
            fail(f"top-level folder is {folder!r}, expected {EXPECTED_FOLDER!r}")

        for req in REQUIRED:
            full = f"{folder}/{req}"
            if full not in names:
                fail(f"missing {full}")

        plugin = json.loads(zf.read(f"{folder}/plugin.json"))
        if not isinstance(plugin, dict):
            fail("plugin.json is not an object")
        name = plugin.get("name")
        if not isinstance(name, str) or not name.strip():
            fail("plugin.json has no name")
        if plugin.get("api_version") != 1:
            fail("plugin.json api_version must be 1")
        if not isinstance(plugin.get("flags", []), list):
            fail("plugin.json flags must be a list")

        # Decky's _download_remote_binaries_for_plugin_with_name requires package.json.
        pkg = json.loads(zf.read(f"{folder}/package.json"))
        if not isinstance(pkg, dict):
            fail("package.json is not an object")
        remote = pkg.get("remote_binary")
        if remote is not None and not isinstance(remote, list):
            fail("package.json remote_binary must be a list")

        js = zf.read(f"{folder}/dist/index.js").decode("utf-8", errors="replace")
        if len(js) < 100:
            fail("dist/index.js looks empty")
        # Decky's CEF page is https://steamloopback.host; direct fetches to a
        # plain-HTTP master are blocked. Runtime traffic must go through the
        # plugin's Python backend (proxy callable).
        for needle in ("fetch(", "EventSource", "XMLHttpRequest"):
            if needle in js:
                fail(f"dist/index.js contains browser network API {needle!r}; use the Python proxy")

        with tempfile.TemporaryDirectory() as tmp:
            zf.extractall(tmp)
            try:
                py_compile.compile(os.path.join(tmp, folder, "main.py"), doraise=True)
            except py_compile.PyCompileError as exc:
                fail(f"main.py syntax error: {exc}")

    print(f"Decky ZIP OK: {zpath} (plugin={name}, folder={folder})")


if __name__ == "__main__":
    main()
