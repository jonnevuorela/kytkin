import asyncio
import json
import os
import subprocess
import urllib.error
import urllib.request
from typing import Any

import decky

PLUGIN_DIR = os.path.dirname(os.path.abspath(__file__))


def _moonlight_appid() -> str:
    appid = os.environ.get("WOLF_MOONLIGHT_APPID", "").strip()
    if appid:
        return appid
    try:
        with open(os.path.join(PLUGIN_DIR, "config.json"), encoding="utf-8") as fh:
            return str(json.load(fh).get("moonlight_appid", "")).strip()
    except (OSError, ValueError):
        return ""


class Plugin:
    async def _main(self):
        decky.logger.info("Wolf Control loaded")

    async def _unload(self):
        decky.logger.info("Wolf Control unloaded")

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
            return {"ok": False, "error": "Set WOLF_MOONLIGHT_APPID or config.json with moonlight_appid in the plugin folder"}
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
