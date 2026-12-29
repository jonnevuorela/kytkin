import asyncio
import glob
import hashlib
import json
import os
import pwd
import re
import ssl
import struct
import subprocess
import urllib.error
import urllib.request
import zipfile
from typing import Any

import decky

PLUGIN_DIR = os.path.dirname(os.path.abspath(__file__))
DEFAULT_UPDATE_REPO = "jonnevuorela/kytkin"


def _update_repo() -> str:
    repo = os.environ.get("KYTKIN_UPDATE_REPO", "").strip()
    if not repo:
        try:
            with open(os.path.join(PLUGIN_DIR, "config.json"), encoding="utf-8") as fh:
                repo = str(json.load(fh).get("update_repo", "")).strip()
        except (OSError, ValueError):
            repo = ""
    return repo or DEFAULT_UPDATE_REPO


def _plugin_version() -> str:
    try:
        with open(os.path.join(PLUGIN_DIR, "package.json"), encoding="utf-8") as fh:
            return str(json.load(fh).get("version", "0.0.0")).strip() or "0.0.0"
    except (OSError, ValueError):
        return "0.0.0"


def _version_key(value: str) -> tuple[int, ...]:
    nums = [int(part) for part in re.findall(r"\d+", value)[:4]]
    while len(nums) < 4:
        nums.append(0)
    return tuple(nums)


def _github_headers() -> dict[str, str]:
    headers = {
        "Accept": "application/vnd.github+json",
        "User-Agent": f"kytkin-decky/{_plugin_version()}",
    }
    token = os.environ.get("KYTKIN_GITHUB_TOKEN", "").strip()
    if token:
        headers["Authorization"] = f"Bearer {token}"
    return headers


def _ssl_context() -> ssl.SSLContext:
    """Use a concrete CA bundle even when Decky's embedded Python cannot see the system store."""
    candidates: list[str] = []
    for env_key in ("SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE"):
        value = os.environ.get(env_key, "").strip()
        if value:
            candidates.append(value)
    try:
        import certifi  # type: ignore

        candidates.append(certifi.where())
    except Exception:
        pass
    candidates.extend(
        [
            "/etc/ssl/certs/ca-certificates.crt",
            "/etc/ssl/cert.pem",
            "/etc/ca-certificates/extracted/tls-ca-bundle.pem",
            "/etc/pki/tls/certs/ca-bundle.crt",
        ]
    )
    candidates.extend(sorted(glob.glob("/usr/lib/python*/site-packages/certifi/cacert.pem"), reverse=True))

    seen: set[str] = set()
    for path in candidates:
        if not path or path in seen:
            continue
        seen.add(path)
        try:
            if os.path.isfile(path) and os.path.getsize(path) > 0:
                return ssl.create_default_context(cafile=path)
        except OSError:
            continue
    return ssl.create_default_context()


def _find_update() -> dict[str, Any]:
    current = _plugin_version()
    repo = _update_repo()
    api = f"https://api.github.com/repos/{repo}/releases?per_page=50"
    req = urllib.request.Request(api, headers=_github_headers())
    try:
        with urllib.request.urlopen(req, timeout=10, context=_ssl_context()) as resp:
            releases = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as err:
        detail = err.read().decode("utf-8", "replace")[:200]
        return {"ok": False, "current_version": current, "error": f"GitHub API HTTP {err.code}: {detail}"}
    except Exception as err:
        return {"ok": False, "current_version": current, "error": str(err)}

    if not isinstance(releases, list):
        return {"ok": False, "current_version": current, "error": "GitHub returned an unexpected response"}

    candidates = []
    for rel in releases:
        if not isinstance(rel, dict) or rel.get("draft") or rel.get("prerelease"):
            continue
        tag = str(rel.get("tag_name", ""))
        match = re.match(r"^v(.+)$", tag)
        if not match or tag.startswith("decky-"):
            continue
        version = match.group(1)
        assets = rel.get("assets") if isinstance(rel.get("assets"), list) else []
        expected = f"kytkin-decky-v{version}.zip"
        asset = next(
            (a for a in assets if isinstance(a, dict) and str(a.get("name", "")) == expected),
            None,
        )
        if asset is None:
            asset = next(
                (
                    a
                    for a in assets
                    if isinstance(a, dict)
                    and re.match(r"^kytkin-decky-v.+\.zip$", str(a.get("name", "")))
                ),
                None,
            )
        candidates.append((_version_key(version), version, rel, asset))

    if not candidates:
        return {
            "ok": True,
            "current_version": current,
            "latest_version": None,
            "has_update": False,
            "message": "No Kytkin release (v*) published on GitHub yet",
        }

    candidates.sort(key=lambda item: item[0], reverse=True)
    _, latest, rel, asset = candidates[0]
    return {
        "ok": True,
        "current_version": current,
        "latest_version": latest,
        "has_update": _version_key(latest) > _version_key(current),
        "tag_name": rel.get("tag_name"),
        "html_url": rel.get("html_url"),
        "asset_name": asset.get("name") if asset else None,
        "asset_url": asset.get("browser_download_url") if asset else None,
    }


def _validate_plugin_zip(path: str) -> str:
    try:
        with zipfile.ZipFile(path) as archive:
            names = archive.namelist()
            if not names:
                return "update ZIP is empty"
            for name in names:
                if name.startswith("/") or ".." in name.split("/"):
                    return "update ZIP contains unsafe paths"
            manifests = [name for name in names if name.endswith("/plugin.json") and name.count("/") == 1]
            if len(manifests) != 1:
                return "update ZIP must contain one top-level plugin folder"
            try:
                meta = json.loads(archive.read(manifests[0]).decode("utf-8"))
            except (ValueError, UnicodeDecodeError) as err:
                return f"invalid plugin.json in update ZIP: {err}"
            if not isinstance(meta, dict) or meta.get("name") != "Kytkin":
                return "update ZIP is not a Kytkin plugin"
            bad = archive.testzip()
            if bad is not None:
                return f"update ZIP is corrupted at {bad}"
    except (OSError, zipfile.BadZipFile) as err:
        return f"invalid update ZIP: {err}"
    return ""


def _download_update(url: str, filename: str) -> dict[str, Any]:
    repo = _update_repo()
    if not isinstance(url, str) or not url.startswith(f"https://github.com/{repo}/releases/download/"):
        return {"ok": False, "error": "update URL is not a Kytkin GitHub release asset"}
    safe_name = os.path.basename(str(filename or "kytkin-decky-update.zip"))
    if not safe_name.endswith(".zip"):
        safe_name += ".zip"
    download_dir = os.environ.get("KYTKIN_DOWNLOAD_DIR", "").strip()
    if not download_dir:
        download_dir = "/home/deck/Downloads" if os.path.isdir("/home/deck/Downloads") else os.path.expanduser("~/Downloads")
    tmp = ""
    try:
        os.makedirs(download_dir, exist_ok=True)
        target = os.path.join(download_dir, safe_name)
        tmp = target + ".part"
        req = urllib.request.Request(url, headers={"User-Agent": _github_headers()["User-Agent"]})
        with urllib.request.urlopen(req, timeout=60, context=_ssl_context()) as resp, open(tmp, "wb") as fh:
            while True:
                chunk = resp.read(64 * 1024)
                if not chunk:
                    break
                fh.write(chunk)
        problem = _validate_plugin_zip(tmp)
        if problem:
            try:
                os.unlink(tmp)
            except OSError:
                pass
            return {"ok": False, "error": problem}
        digest = hashlib.sha256()
        with open(tmp, "rb") as fh:
            for chunk in iter(lambda: fh.read(64 * 1024), b""):
                digest.update(chunk)
        os.chmod(tmp, 0o644)
        os.replace(tmp, target)
        return {"ok": True, "path": target, "name": safe_name, "sha256": digest.hexdigest()}
    except Exception as err:
        if tmp:
            try:
                os.unlink(tmp)
            except OSError:
                pass
        return {"ok": False, "error": str(err)}


def _open_release(url: str) -> dict[str, Any]:
    repo = _update_repo()
    if not isinstance(url, str) or not url.startswith(f"https://github.com/{repo}/releases"):
        return {"ok": False, "error": "not a Kytkin release URL"}
    try:
        subprocess.Popen(
            ["steam", f"steam://openurl/{url}"],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        return {"ok": True}
    except OSError as err:
        return {"ok": False, "error": str(err)}


def _read_cstring(data: bytes, pos: int) -> tuple[str, int]:
    end = data.index(b"\x00", pos)
    return data[pos:end].decode("utf-8", "replace"), end + 1


def _parse_binary_vdf(data: bytes, pos: int) -> tuple[dict[str, Any], int]:
    out: dict[str, Any] = {}
    while pos < len(data):
        typ = data[pos]
        pos += 1
        if typ == 0x08:
            break
        key, pos = _read_cstring(data, pos)
        if typ == 0x00:
            value, pos = _parse_binary_vdf(data, pos)
        elif typ == 0x01:
            value, pos = _read_cstring(data, pos)
        elif typ == 0x02:
            value = int.from_bytes(data[pos:pos + 4], "little", signed=False)
            pos += 4
        elif typ == 0x03:
            value = struct.unpack("<f", data[pos:pos + 4])[0]
            pos += 4
        elif typ == 0x07:
            value = int.from_bytes(data[pos:pos + 8], "little", signed=False)
            pos += 8
        else:
            raise ValueError(f"unsupported binary VDF type {typ}")
        out[key] = value
    return out, pos


def _shortcuts_entries(path: str) -> dict[str, Any]:
    with open(path, "rb") as fh:
        data = fh.read()
    if not data or data[0] != 0x00:
        return {}
    root_key, pos = _read_cstring(data, 1)
    root, _ = _parse_binary_vdf(data, pos)
    if root_key == "shortcuts":
        return root
    if isinstance(root.get(root_key), dict):
        return root[root_key]
    return root


def _detect_moonlight_appid() -> str:
    """Find the Moonlight Non-Steam shortcut AppID in Steam shortcuts.vdf."""
    userdata_roots: set[str] = set()
    home_candidates = [os.environ.get("HOME", "").strip(), "/home/deck"]
    home_candidates.extend(glob.glob("/home/*"))
    for home in home_candidates:
        if not home or not os.path.isdir(home):
            continue
        userdata_roots.add(os.path.join(home, ".local", "share", "Steam", "userdata"))
        userdata_roots.add(os.path.join(home, ".steam", "steam", "userdata"))
    shortcut_files: set[str] = set()
    for root in userdata_roots:
        shortcut_files.update(glob.glob(os.path.join(root, "*", "config", "shortcuts.vdf")))

    names = ("AppName", "Exe", "StartDir", "FlatpakAppID", "LaunchOptions")
    moon_re = re.compile(r"(?:^|[^a-z0-9])moonlight(?:[^a-z0-9]|$)", re.IGNORECASE)
    candidates: list[tuple[int, int, str, int]] = []
    for path in sorted(shortcut_files):
        try:
            entries = _shortcuts_entries(path)
        except (OSError, ValueError, IndexError):
            continue
        for entry in entries.values():
            if not isinstance(entry, dict):
                continue
            appid = entry.get("appid")
            if not isinstance(appid, int):
                continue
            blob = " ".join(str(entry.get(key, "")) for key in names)
            if not moon_re.search(blob) or entry.get("IsHidden"):
                continue
            last_played = entry.get("LastPlayTime", 0)
            if not isinstance(last_played, int):
                last_played = 0
            app_name = str(entry.get("AppName", ""))
            # Prefer the most recently played Moonlight shortcut; exact "Moonlight"
            # wins ties, then the alphabetically first entry.
            score = 1 if app_name.strip().lower() == "moonlight" else 0
            candidates.append((last_played, score, app_name, appid & 0xFFFFFFFF))
    if not candidates:
        return ""
    candidates.sort(key=lambda item: (item[0], item[1], item[2]), reverse=True)
    return str(candidates[0][3])


def _moonlight_appid() -> str:
    appid = os.environ.get("KYTKIN_MOONLIGHT_APPID", "").strip()
    if appid:
        return appid
    try:
        with open(os.path.join(PLUGIN_DIR, "config.json"), encoding="utf-8") as fh:
            appid = str(json.load(fh).get("moonlight_appid", "")).strip()
            if appid:
                return appid
    except (OSError, ValueError):
        pass
    return _detect_moonlight_appid()


def _launch_steam_uri(uri: str) -> None:
    args = ["steam", uri]
    env = os.environ.copy()
    if os.geteuid() == 0:
        try:
            account = pwd.getpwnam("deck")
        except KeyError:
            account = None
        if account is not None:
            runtime_dir = f"/run/user/{account.pw_uid}"
            env["HOME"] = account.pw_dir
            env["USER"] = account.pw_name
            env["LOGNAME"] = account.pw_name
            env["XDG_RUNTIME_DIR"] = runtime_dir
            env_args = [
                f"HOME={env['HOME']}",
                f"USER={env['USER']}",
                f"LOGNAME={env['LOGNAME']}",
                f"XDG_RUNTIME_DIR={runtime_dir}",
            ]
            if os.path.exists(os.path.join(runtime_dir, "bus")):
                env["DBUS_SESSION_BUS_ADDRESS"] = f"unix:path={runtime_dir}/bus"
                env_args.append(f"DBUS_SESSION_BUS_ADDRESS={env['DBUS_SESSION_BUS_ADDRESS']}")
            args = [
                "runuser", "-u", account.pw_name, "--",
                "env", *env_args,
                "steam", uri,
            ]
    subprocess.Popen(
        args,
        env=env,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        start_new_session=True,
    )


class Plugin:
    async def _main(self):
        decky.logger.info("Kytkin loaded")

    async def _unload(self):
        decky.logger.info("Kytkin unloaded")

    async def proxy(self, method: str, base_url: str, token: str, path: str, body: str = "") -> dict[str, Any]:
        """Optional REST proxy when the Steam browser blocks direct requests."""
        if method not in ("GET", "POST", "PUT", "DELETE"):
            return {"ok": False, "error": "method not allowed"}
        if not (base_url.startswith("http://") or base_url.startswith("https://")):
            return {"ok": False, "error": "invalid base url"}
        if not path.startswith("/api/"):
            return {"ok": False, "error": "path not allowed"}
        data = body.encode("utf-8") if body else None
        req = urllib.request.Request(base_url.rstrip("/") + path, data=data, method=method)
        req.add_header("Authorization", "Bearer " + token)
        if data is not None:
            req.add_header("Content-Type", "application/json")

        def perform() -> dict[str, Any]:
            try:
                with urllib.request.urlopen(req, timeout=8) as resp:
                    return {"ok": True, "status": resp.status, "body": resp.read().decode("utf-8")}
            except urllib.error.HTTPError as err:
                return {"ok": True, "status": err.code, "body": err.read().decode("utf-8")}
            except Exception as err:  # network errors should reach the UI as data
                return {"ok": False, "error": str(err)}

        return await asyncio.to_thread(perform)

    async def launch_moonlight(self) -> dict[str, Any]:
        appid = _moonlight_appid()
        if not appid.isdigit():
            return {
                "ok": False,
                "error": "No Moonlight Non-Steam shortcut found in Steam. Add Moonlight to Steam, or set KYTKIN_MOONLIGHT_APPID / moonlight_appid in the plugin config.json.",
            }
        try:
            await asyncio.to_thread(_launch_steam_uri, f"steam://rungameid/{appid}")
        except OSError as err:
            return {"ok": False, "error": str(err)}
        return {"ok": True}

    async def get_version(self) -> str:
        """Return the installed Kytkin plugin version."""
        return _plugin_version()

    async def check_update(self) -> dict[str, Any]:
        """Return the newest Kytkin release and compare its Decky asset to this plugin."""
        return await asyncio.to_thread(_find_update)

    async def download_update(self, url: str, filename: str) -> dict[str, Any]:
        """Download a verified Kytkin release ZIP to ~/Downloads."""
        return await asyncio.to_thread(_download_update, url, filename)

    async def open_update_page(self, url: str) -> dict[str, Any]:
        """Open a Kytkin GitHub release page in the Steam browser."""
        return await asyncio.to_thread(_open_release, url)
