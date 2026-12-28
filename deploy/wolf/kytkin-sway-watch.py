#!/usr/bin/env python3
"""Small Sway helper for Kytkin's direct Steam Big Picture session.

- Focuses Steam again when the game/other window closes.
- Maps L1+R1+D-pad Left/Right on the Wolf virtual gamepad to Sway focus
  prev/next for cycling stacked windows.

The script is mounted into the Steam app container at
/usr/local/bin/kytkin-sway-watch and started from the Sway config.
"""
from __future__ import annotations

import glob
import json
import os
import struct
import subprocess
import sys
import threading
import time

BTN_TL = 0x136
BTN_TR = 0x137
BTN_DPAD_LEFT = 0x222
BTN_DPAD_RIGHT = 0x223
EV_KEY = 0x01
EV_ABS = 0x03
ABS_HAT0X = 0x10


def log(message: str) -> None:
    print(f"kytkin-sway-watch: {message}", file=sys.stderr, flush=True)


def swaymsg(*args: str, timeout: float = 2.0) -> subprocess.CompletedProcess[bytes]:
    return subprocess.run(
        ["swaymsg", *args],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        timeout=timeout,
        check=False,
    )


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
            if child.get("type") == "con" and child.get("pid"):
                props = child.get("window_properties") or {}
                app_id = str(child.get("app_id") or "")
                cls = str(props.get("class") or app_id or "")
                windows.append(
                    {
                        "id": child.get("id"),
                        "app_id": app_id,
                        "class": cls,
                        "focused": bool(child.get("focused")),
                        "name": str(child.get("name") or ""),
                    }
                )
            walk(child)

    walk(tree)
    return windows


def is_steam_ui(window: dict) -> bool:
    labels = {window.get("app_id", "").lower(), window.get("class", "").lower()}
    return bool(labels & {"steam", "steamwebhelper"})


def is_ignored(window: dict) -> bool:
    labels = {window.get("app_id", "").lower(), window.get("class", "").lower()}
    return bool(labels & {"mako", "xdg-desktop-portal-gtk", "xdg-desktop-portal"})


def check_focus() -> None:
    """Bring Steam back to focus when no game/other app window is present."""
    try:
        windows = collect_windows()
    except Exception:
        return
    steam = [w for w in windows if is_steam_ui(w)]
    others = [w for w in windows if not is_steam_ui(w) and not is_ignored(w)]
    if steam and not others and not any(w["focused"] for w in steam):
        swaymsg(f"[con_id={steam[0]['id']}]", "focus")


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
        check_focus()
        try:
            assert proc.stdout is not None
            for line in proc.stdout:
                if stop.is_set():
                    break
                if line.strip().startswith("{"):
                    check_focus()
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=1)
            except subprocess.TimeoutExpired:
                proc.kill()
        if not stop.is_set():
            stop.wait(1.0)


class InputState:
    def __init__(self) -> None:
        self.tl = False
        self.tr = False
        self.left = False
        self.right = False
        self.hat_left = False
        self.hat_right = False
        self.fired_left = False
        self.fired_right = False

    def update(self, typ: int, code: int, value: int) -> None:
        if typ == EV_KEY:
            pressed = value != 0
            if code == BTN_TL:
                self.tl = pressed
            elif code == BTN_TR:
                self.tr = pressed
            elif code == BTN_DPAD_LEFT:
                self.left = pressed
            elif code == BTN_DPAD_RIGHT:
                self.right = pressed
        elif typ == EV_ABS and code == ABS_HAT0X:
            self.hat_left = value < 0
            self.hat_right = value > 0
        both = self.tl and self.tr
        left = both and (self.left or self.hat_left)
        right = both and (self.right or self.hat_right)
        if left and not self.fired_left:
            self.fired_left = True
            swaymsg("focus", "prev")
        elif not left:
            self.fired_left = False
        if right and not self.fired_right:
            self.fired_right = True
            swaymsg("focus", "next")
        elif not right:
            self.fired_right = False


def input_loop_for_device(path: str, stop: threading.Event) -> None:
    try:
        fd = open(path, "rb", buffering=0)
    except OSError:
        return
    state = InputState()
    try:
        while not stop.is_set():
            data = fd.read(24 * 64)
            if not data:
                time.sleep(0.05)
                continue
            for offset in range(0, len(data) - 23, 24):
                try:
                    _sec, _usec, typ, code, value = struct.unpack_from("<qqHHi", data, offset)
                except struct.error:
                    continue
                state.update(typ, code, value)
    except OSError:
        pass
    finally:
        try:
            fd.close()
        except OSError:
            pass


def watch_inputs(stop: threading.Event) -> None:
    opened: set[str] = set()
    warned = False
    while not stop.is_set():
        for path in sorted(glob.glob("/dev/input/event*")):
            if path in opened:
                continue
            opened.add(path)
            threading.Thread(target=input_loop_for_device, args=(path, stop), daemon=True).start()
        if not opened and not warned:
            log("waiting for /dev/input/event* devices")
            warned = True
        stop.wait(2.0)


def main() -> int:
    stop = threading.Event()
    threading.Thread(target=watch_sway_windows, args=(stop,), daemon=True).start()
    threading.Thread(target=watch_inputs, args=(stop,), daemon=True).start()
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
