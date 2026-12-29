#!/usr/bin/env python3
"""Focus helper for Kytkin's direct Steam Big Picture Sway session.

- Keeps Steam Big Picture out of Sway fullscreen so a launched game is visible.
- Focuses a newly mapped game window instead of leaving focus on Steam.
- Refocuses Steam when the last game/other window closes.

The script is mounted into the Steam app container at
/usr/local/bin/kytkin-sway-watch and started from the Sway config.
"""
from __future__ import annotations

import json
import subprocess
import sys
import threading
import time

IGNORED_LABELS = {
    "mako",
    "swaynag",
    "xdg-desktop-portal",
    "xdg-desktop-portal-gtk",
    "xdg-desktop-portal-gnome",
}
STEAM_LABELS = {"steam", "steamwebhelper"}


def log(message: str) -> None:
    print(f"kytkin-sway-watch: {message}", file=sys.stderr, flush=True)


def swaymsg(*args: str, timeout: float = 2.0) -> subprocess.CompletedProcess[bytes]:
    try:
        return subprocess.run(
            ["swaymsg", *args],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=timeout,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired):
        return subprocess.CompletedProcess(["swaymsg", *args], 1)


def window_from_node(node: dict) -> dict:
    props = node.get("window_properties") or {}
    app_id = str(node.get("app_id") or "")
    cls = str(props.get("class") or "")
    return {
        "id": node.get("id"),
        "app_id": app_id,
        "class": cls,
        "focused": bool(node.get("focused")),
        "fullscreen_mode": int(node.get("fullscreen_mode") or 0),
        "name": str(node.get("name") or ""),
    }


def collect_windows() -> list[dict]:
    result = subprocess.run(
        ["swaymsg", "-t", "get_tree", "-r"],
        capture_output=True,
        timeout=2.0,
        check=True,
    )
    tree = json.loads(result.stdout.decode("utf-8"))
    windows: list[dict] = []

    def walk(node: dict) -> None:
        for child in node.get("nodes", []) + node.get("floating_nodes", []):
            if child.get("type") == "con":
                props = child.get("window_properties") or {}
                is_view = bool(
                    child.get("app_id")
                    or props.get("class")
                    or child.get("shell")
                    or child.get("pid")
                )
                if is_view and child.get("id") is not None:
                    windows.append(window_from_node(child))
            walk(child)

    walk(tree)
    return windows


def labels(window: dict) -> set[str]:
    return {str(window.get("app_id", "")).lower(), str(window.get("class", "")).lower()}


def is_steam_ui(window: dict) -> bool:
    return bool(labels(window) & STEAM_LABELS)


def is_ignored(window: dict) -> bool:
    return bool(labels(window) & IGNORED_LABELS)


def focus_window(window_id: int) -> None:
    swaymsg(f"[con_id={window_id}]", "focus")


def focus_steam(steam: list[dict]) -> None:
    if steam and not any(w["focused"] for w in steam):
        focus_window(steam[0]["id"])


def reconcile(event: dict | None = None) -> None:
    try:
        windows = collect_windows()
    except Exception:
        return

    steam = [w for w in windows if is_steam_ui(w)]
    others = [w for w in windows if not is_steam_ui(w) and not is_ignored(w)]

    # Steam Big Picture must never cover a game as a fullscreen Sway view.
    for window in steam:
        if window["fullscreen_mode"] != 0:
            swaymsg(f"[con_id={window['id']}]", "fullscreen", "disable")

    if event:
        change = str(event.get("change") or "")
        container = event.get("container") or {}
        if change == "new" and container.get("id") is not None:
            candidate = window_from_node(container)
            if not is_steam_ui(candidate) and not is_ignored(candidate):
                focus_window(candidate["id"])
                return

    if not others:
        focus_steam(steam)
        return

    if not any(w["focused"] for w in others) and not any(w["focused"] for w in steam):
        # Nothing tracked has focus (for example a transient popup just closed).
        focus_window(others[-1]["id"])


def watch_sway_windows(stop: threading.Event) -> None:
    while not stop.is_set():
        try:
            proc = subprocess.Popen(
                ["swaymsg", "-t", "subscribe", "-m", '["window"]'],
                stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL,
                text=True,
            )
        except OSError as exc:
            log(f"cannot subscribe to Sway events: {exc}")
            stop.wait(2.0)
            continue
        reconcile()
        try:
            assert proc.stdout is not None
            for line in proc.stdout:
                if stop.is_set():
                    break
                text = line.strip()
                if not text.startswith("{"):
                    continue
                try:
                    event = json.loads(text)
                except json.JSONDecodeError:
                    reconcile()
                else:
                    reconcile(event)
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=1)
            except subprocess.TimeoutExpired:
                proc.kill()
        if not stop.is_set():
            stop.wait(1.0)


def main() -> int:
    stop = threading.Event()
    threading.Thread(target=watch_sway_windows, args=(stop,), daemon=True).start()
    try:
        while True:
            time.sleep(3600)
    except KeyboardInterrupt:
        pass
    finally:
        stop.set()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
