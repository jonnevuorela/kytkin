#!/usr/bin/env python3
"""Translate Wolf's virtual gamepad into X11 pointer and keyboard input.

Desktop-oriented Wolf apps such as Epic Games and Heroic have no native
gamepad navigation. This helper is started from Sway only when
KYTKIN_GAMEPAD_BRIDGE=1 and uses libXtst against the session Xwayland display.
"""

from __future__ import annotations

import ctypes
import glob
import json
import os
import select
import struct
import subprocess
import time

EV_KEY = 1
EV_ABS = 3

ABS_X = 0
ABS_Y = 1
ABS_HAT0X = 16
ABS_HAT0Y = 17

BTN_SOUTH = 304
BTN_EAST = 305
BTN_NORTH = 307
BTN_WEST = 308
BTN_SELECT = 314
BTN_START = 315

INPUT_EVENT = struct.Struct("@llHHi")
EVENT_SIZE = INPUT_EVENT.size

STICK_DEADZONE = 9000
STICK_SPEED = 12.0
HAT_SPEED = 7.0


def load_x11():
    x11 = ctypes.CDLL("libX11.so.6")
    xtst = ctypes.CDLL("libXtst.so.6")
    x11.XOpenDisplay.argtypes = [ctypes.c_char_p]
    x11.XOpenDisplay.restype = ctypes.c_void_p
    x11.XCloseDisplay.argtypes = [ctypes.c_void_p]
    x11.XFlush.argtypes = [ctypes.c_void_p]
    x11.XStringToKeysym.argtypes = [ctypes.c_char_p]
    x11.XStringToKeysym.restype = ctypes.c_ulong
    x11.XKeysymToKeycode.argtypes = [ctypes.c_void_p, ctypes.c_ulong]
    x11.XKeysymToKeycode.restype = ctypes.c_uint
    xtst.XTestFakeRelativeMotionEvent.argtypes = [ctypes.c_void_p, ctypes.c_int, ctypes.c_int, ctypes.c_ulong]
    xtst.XTestFakeRelativeMotionEvent.restype = ctypes.c_int
    xtst.XTestFakeButtonEvent.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_int, ctypes.c_ulong]
    xtst.XTestFakeButtonEvent.restype = ctypes.c_int
    xtst.XTestFakeKeyEvent.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_int, ctypes.c_ulong]
    xtst.XTestFakeKeyEvent.restype = ctypes.c_int
    return x11, xtst


def find_joystick() -> str | None:
    nodes = []
    for path in glob.glob("/dev/input/event*"):
        try:
            nodes.append((path, os.stat(path).st_rdev))
        except OSError:
            continue
    for data in sorted(glob.glob("/run/udev/data/c13:*")):
        try:
            text = open(data, encoding="utf-8", errors="ignore").read()
        except OSError:
            continue
        if "E:ID_INPUT_JOYSTICK=1" not in text:
            continue
        try:
            major_s, minor_s = os.path.basename(data)[1:].split(":", 1)
            rdev = os.makedev(int(major_s), int(minor_s))
        except ValueError:
            continue
        for node, node_rdev in nodes:
            if node_rdev == rdev:
                return node
    return None


class Bridge:
    def __init__(self, x11, xtst, mode: str):
        self.x11 = x11
        self.xtst = xtst
        self.mode = mode
        self.display = None
        self.keys: dict[str, int] = {}
        self.stick_x = 0
        self.stick_y = 0
        self.hat_x = 0
        self.hat_y = 0
        self.hat_keys: set[str] = set()
        self.pressed_buttons: set[int] = set()
        self.target = os.environ.get("KYTKIN_GAMEPAD_BRIDGE_WINDOW", "")
        self.focused = True

    def open_display(self) -> bool:
        if self.display:
            return True
        self.display = self.x11.XOpenDisplay(None)
        return bool(self.display)

    def keycode(self, name: str) -> int:
        if name not in self.keys:
            symbol = self.x11.XStringToKeysym(name.encode())
            self.keys[name] = int(self.x11.XKeysymToKeycode(self.display, symbol))
        return self.keys[name]

    def flush(self) -> None:
        if self.display:
            self.x11.XFlush(self.display)

    def tap_key(self, name: str) -> None:
        code = self.keycode(name)
        if code:
            self.xtst.XTestFakeKeyEvent(self.display, code, 1, 0)
            self.xtst.XTestFakeKeyEvent(self.display, code, 0, 0)
            self.flush()

    def set_key(self, name: str, pressed: bool) -> None:
        code = self.keycode(name)
        if code:
            self.xtst.XTestFakeKeyEvent(self.display, code, 1 if pressed else 0, 0)

    def update_hat_keys(self) -> None:
        desired: set[str] = set()
        if self.hat_x > 0:
            desired.add("Right")
        elif self.hat_x < 0:
            desired.add("Left")
        if self.hat_y > 0:
            desired.add("Down")
        elif self.hat_y < 0:
            desired.add("Up")
        for name in self.hat_keys - desired:
            self.set_key(name, False)
        for name in desired - self.hat_keys:
            self.set_key(name, True)
        if desired != self.hat_keys:
            self.hat_keys = desired
            self.flush()

    def reset_input(self) -> None:
        for name in self.hat_keys:
            self.set_key(name, False)
        self.hat_keys.clear()
        for number in self.pressed_buttons:
            self.xtst.XTestFakeButtonEvent(self.display, number, 0, 0)
        self.pressed_buttons.clear()
        self.stick_x = self.stick_y = 0
        self.hat_x = self.hat_y = 0
        self.flush()

    def launcher_focused(self) -> bool:
        if not self.target:
            return True
        try:
            result = subprocess.run(
                ["swaymsg", "-t", "get_tree", "-r"],
                capture_output=True,
                timeout=1.0,
                check=True,
            )
            tree = json.loads(result.stdout.decode("utf-8"))
        except (OSError, subprocess.SubprocessError, ValueError):
            return False
        needle = "".join(ch for ch in self.target.lower() if ch.isalnum())
        found = False

        def walk(node: dict) -> None:
            nonlocal found
            if found:
                return
            if node.get("type") == "con" and node.get("focused"):
                props = node.get("window_properties") or {}
                text = " ".join(
                    str(value or "")
                    for value in (
                        node.get("app_id"),
                        props.get("class"),
                        props.get("instance"),
                        node.get("name"),
                    )
                )
                normalized = "".join(ch for ch in text.lower() if ch.isalnum())
                if needle and needle in normalized:
                    found = True
                    return
            for child in node.get("nodes", []) + node.get("floating_nodes", []):
                walk(child)

        walk(tree)
        return found

    def mouse_button(self, number: int, pressed: bool) -> None:
        self.xtst.XTestFakeButtonEvent(self.display, number, 1 if pressed else 0, 0)
        if pressed:
            self.pressed_buttons.add(number)
        else:
            self.pressed_buttons.discard(number)
        self.flush()

    def handle_key(self, code: int, value: int) -> None:
        if value == 2 or self.mode != "1" or not self.focused:
            return
        pressed = value == 1
        if code == BTN_SOUTH:
            self.mouse_button(1, pressed)
        elif code == BTN_WEST:
            self.mouse_button(3, pressed)
        elif pressed and code in (BTN_EAST, BTN_SELECT):
            self.tap_key("Escape")
        elif pressed and code in (BTN_NORTH, BTN_START):
            self.tap_key("Return")

    def handle_abs(self, code: int, value: int) -> None:
        if not self.focused:
            return
        if code == ABS_X:
            self.stick_x = value
        elif code == ABS_Y:
            self.stick_y = value
        elif code == ABS_HAT0X:
            self.hat_x = value
            if self.mode == "lutris":
                self.update_hat_keys()
        elif code == ABS_HAT0Y:
            self.hat_y = value
            if self.mode == "lutris":
                self.update_hat_keys()

    def tick(self) -> None:
        if not self.display or self.mode == "lutris" or not self.focused:
            return
        dx = 0.0
        dy = 0.0
        if abs(self.stick_x) > STICK_DEADZONE:
            dx += self.stick_x / 32768.0 * STICK_SPEED
        if abs(self.stick_y) > STICK_DEADZONE:
            dy += self.stick_y / 32768.0 * STICK_SPEED
        dx += self.hat_x * HAT_SPEED
        dy += self.hat_y * HAT_SPEED
        if not dx and not dy:
            return
        self.xtst.XTestFakeRelativeMotionEvent(self.display, int(round(dx)), int(round(dy)), 0)
        self.flush()


def main() -> int:
    mode = os.environ.get("KYTKIN_GAMEPAD_BRIDGE", "")
    if mode not in ("1", "lutris"):
        return 0
    os.environ.setdefault("DISPLAY", ":0")
    x11, xtst = load_x11()
    bridge = Bridge(x11, xtst, mode)
    fd = -1
    last_focus_check = 0.0
    while True:
        if not bridge.open_display():
            time.sleep(0.5)
            continue
        now = time.monotonic()
        if now - last_focus_check >= 0.4:
            last_focus_check = now
            focused = bridge.launcher_focused()
            if focused != bridge.focused:
                if bridge.focused:
                    bridge.reset_input()
                bridge.focused = focused
        if fd < 0:
            node = find_joystick()
            if not node:
                time.sleep(0.5)
                continue
            try:
                fd = os.open(node, os.O_RDONLY | os.O_NONBLOCK)
            except OSError:
                time.sleep(0.5)
                continue
            bridge.reset_input()
        try:
            ready, _, _ = select.select([fd], [], [], 0.016)
        except (OSError, ValueError):
            ready = []
            try:
                os.close(fd)
            except OSError:
                pass
            fd = -1
            time.sleep(0.2)
            continue
        if ready:
            try:
                data = os.read(fd, EVENT_SIZE * 64)
            except BlockingIOError:
                data = b""
            except OSError:
                data = b""
                bridge.reset_input()
                try:
                    os.close(fd)
                except OSError:
                    pass
                fd = -1
            for offset in range(0, len(data) - EVENT_SIZE + 1, EVENT_SIZE):
                _, _, ev_type, code, value = INPUT_EVENT.unpack_from(data, offset)
                if ev_type == EV_KEY:
                    bridge.handle_key(code, value)
                elif ev_type == EV_ABS:
                    bridge.handle_abs(code, value)
        bridge.tick()


if __name__ == "__main__":
    raise SystemExit(main())
