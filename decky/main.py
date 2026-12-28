import asyncio
import glob
import json
import os
import re
import ssl
import subprocess
import urllib.error
import urllib.request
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
        match = re.match(r"^decky-v(.+)$", tag)
        if not match:
            continue
        version = match.group(1).lstrip("v")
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
            "message": "No Decky release (decky-v*) published on GitHub yet",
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
        os.chmod(tmp, 0o644)
        os.replace(tmp, target)
        return {"ok": True, "path": target, "name": safe_name}
    except Exception as err:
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


def _moonlight_appid() -> str:
    appid = os.environ.get("KYTKIN_MOONLIGHT_APPID", "").strip()
    if appid:
        return appid
    try:
        with open(os.path.join(PLUGIN_DIR, "config.json"), encoding="utf-8") as fh:
            return str(json.load(fh).get("moonlight_appid", "")).strip()
    except (OSError, ValueError):
        return ""


class Plugin:
    async def _main(self):
        decky.logger.info("Kytkin loaded")

    async def _unload(self):
        decky.logger.info("Kytkin unloaded")

    async def proxy(self, method: str, base_url: str, token: str, path: str, body: str = "") -> dict[str, Any]:
        """Optional REST proxy when the Steam browser blocks direct requests."""
        if method not in ("GET", "POST"):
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
            return {"ok": False, "error": "Set KYTKIN_MOONLIGHT_APPID or config.json with moonlight_appid in the plugin folder"}
        try:
            await asyncio.to_thread(
                subprocess.Popen,
                ["steam", f"steam://rungameid/{appid}"],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                start_new_session=True,
            )
        except OSError as err:
            return {"ok": False, "error": str(err)}
        return {"ok": True}

    async def check_update(self) -> dict[str, Any]:
        """Return the newest decky-v* GitHub release and compare it to this plugin."""
        return await asyncio.to_thread(_find_update)

    async def download_update(self, url: str, filename: str) -> dict[str, Any]:
        """Download a verified Kytkin release ZIP to ~/Downloads."""
        return await asyncio.to_thread(_download_update, url, filename)

    async def open_update_page(self, url: str) -> dict[str, Any]:
        """Open a Kytkin GitHub release page in the Steam browser."""
        return await asyncio.to_thread(_open_release, url)
