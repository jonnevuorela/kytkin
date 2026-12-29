#!/usr/bin/env python3
"""Generate Wolf app entries for Kytkin's stream service.

Reads the host's installed game libraries and writes managed app blocks into
/etc/wolf/cfg/config.toml. Existing paired clients, certificates and unrelated
profiles are preserved.
"""
from __future__ import annotations

import glob
import json
import os
import re
import shutil
import sys
import uuid
from pathlib import Path

try:
    import tomllib
except ImportError:  # pragma: no cover
    tomllib = None

CONFIG = Path(os.environ.get("KYTKIN_WOLF_CONFIG", "/etc/wolf/cfg/config.toml"))
DEFAULT_TEMPLATE = Path(__file__).resolve().parent / "files" / "wolf-config-default.v7.toml"
BEGIN = "# kytkin-apps-begin (managed by Kytkin stream service)"
END = "# kytkin-apps-end"
GSTREAMER_MARKER = "######################\n# Gstreamer:"


def read_env(path: str | None) -> dict[str, str]:
    env = dict(os.environ)
    if path and os.path.isfile(path):
        try:
            for raw in Path(path).read_text(encoding="utf-8").splitlines():
                line = raw.strip()
                if not line or line.startswith("#") or "=" not in line:
                    continue
                key, value = line.split("=", 1)
                key, value = key.strip(), value.strip()
                if len(value) >= 2 and value[0] in "\"'" and value[-1] == value[0]:
                    value = value[1:-1]
                if key and value and key not in env:
                    env[key] = value
        except OSError:
            pass
    return env


def find_host_home() -> Path:
    explicit = os.environ.get("KYTKIN_HOST_HOME", "").strip()
    if explicit and Path(explicit).is_dir():
        return Path(explicit)
    homes = [Path(p) for p in glob.glob("/home/*") if Path(p).is_dir()]
    for marker in (".local/share/Steam", ".local/share/lutris", ".config/heroic"):
        for home in homes:
            if (home / marker).exists():
                return home
    for home in homes:
        if home.name not in ("lost+found",):
            return home
    return Path.home()


def q(value: str) -> str:
    value = str(value)
    if "'" not in value and "\n" not in value:
        return "'" + value + "'"
    return json.dumps(value)


def toml_list(values: list[str]) -> str:
    return "[" + ", ".join(q(v) for v in values) + "]"


def add_mount(mounts: list[str], source: str, target: str, mode: str = "rw") -> None:
    source = str(source)
    if not source:
        return
    entry = f"{source}:{target}:{mode}"
    if entry not in mounts:
        mounts.append(entry)


def base_json(hostname: str, cap_add: list[str], nofile: int = 10240) -> str:
    obj = {
        "Hostname": hostname,
        "HostConfig": {
            "IpcMode": "host",
            "CapAdd": cap_add,
            "SecurityOpt": ["seccomp=unconfined", "apparmor=unconfined"],
            "Ulimits": [{"Name": "nofile", "Hard": nofile, "Soft": nofile}],
            "Privileged": False,
            "DeviceCgroupRules": ["c 13:* rmw", "c 244:* rmw"],
        },
    }
    return json.dumps(obj, indent=2)


def app_block(app: dict) -> str:
    mounts = "[\n" + "\n".join("            " + q(m) + "," for m in app["mounts"]) + "\n        ]" if app["mounts"] else "[]"
    devices = "[" + ", ".join(q(d) for d in app.get("devices", [])) + "]"
    env = "[\n" + "\n".join("            " + q(e) + "," for e in app["env"]) + "\n        ]"
    icon = app.get("icon") or ""
    lines = [
        "    [[profiles.apps]]",
    ]
    if icon:
        lines.append(f"    icon_png_path = {q(icon)}")
    lines += [
        "    start_virtual_compositor = true",
        f"    title = {q(app['title'])}",
        "",
        "        [profiles.apps.runner]",
        f"        base_create_json = '''{app['base']}'''",
        f"        devices = {devices}",
        f"        env = {env}",
        f"        image = {q(app['image'])}",
        f"        mounts = {mounts}",
        f"        name = {q(app['name'])}",
        "        ports = []",
        "        type = 'docker'",
    ]
    return "\n".join(lines) + "\n"


def sanitize_hostname(value: str) -> str:
    cleaned = re.sub(r"[^A-Za-z0-9-]", "-", value.strip()).strip("-")
    return (cleaned or "kytkin")[:55]


def update_env_file(path: str | None, key: str, value: str) -> None:
    if not path or not os.path.isfile(path):
        return
    lines = Path(path).read_text(encoding="utf-8").splitlines()
    found = False
    out: list[str] = []
    for line in lines:
        if line.strip().startswith(key + "="):
            out.append(f"{key}={value}")
            found = True
        else:
            out.append(line)
    if not found:
        out.append(f"{key}={value}")
    tmp = path + ".tmp"
    Path(tmp).write_text("\n".join(out) + "\n", encoding="utf-8")
    os.replace(tmp, path)


def steam_candidate_ok(p: Path) -> Path | None:
    if (p / "steamapps").is_dir():
        return p
    if p.name == "steamapps" and p.is_dir():
        return p.parent
    if (p / "steam" / "steamapps").is_dir():
        return p / "steam"
    return None


def steam_library_path(env: dict[str, str], home: Path) -> tuple[Path | None, bool]:
    raw = env.get("WOLF_STEAM_LIBRARY", "").strip()
    resolved_from_default = False
    if raw:
        if raw == "~":
            expanded = str(home)
        elif raw.startswith("~/"):
            expanded = str(home / raw[2:])
        else:
            expanded = raw
        found = steam_candidate_ok(Path(expanded))
        if found is not None:
            try:
                found = found.resolve()
            except OSError:
                pass
            return found, (str(found) != raw)
        # A default-like tilde path can fall back to the real Steam location below.
        if raw.startswith("~") or raw in (".steam/steam", ".steam"):
            resolved_from_default = True
        else:
            return None, False
    candidates = [home / ".steam/steam", home / ".local/share/Steam", home / ".steam"]
    for c in candidates:
        found = steam_candidate_ok(c)
        if found is not None:
            try:
                found = found.resolve()
            except OSError:
                pass
            return found, resolved_from_default or raw.startswith("~") or not raw
    return None, False


def steam_app(env: dict[str, str], home: Path, prefix: str, env_file: str | None = None) -> dict | None:
    root, should_update_env = steam_library_path(env, home)
    if not root or not (root / "steamapps").is_dir():
        return None
    if should_update_env and env_file:
        update_env_file(env_file, "WOLF_STEAM_LIBRARY", str(root))
        env["WOLF_STEAM_LIBRARY"] = str(root)
    mounts: list[str] = []
    add_mount(mounts, root / "steamapps", "/home/retro/.local/share/Steam/steamapps")
    for sub in ("config", "userdata"):
        p = root / sub
        if p.is_dir():
            add_mount(mounts, p, f"/home/retro/.local/share/Steam/{sub}")
    local_vdf = root / "local.vdf"
    if local_vdf.is_file():
        add_mount(mounts, local_vdf, "/home/retro/.local/share/Steam/local.vdf")
    libraries = [root]
    folders = root / "steamapps/libraryfolders.vdf"
    if folders.is_file():
        try:
            for match in re.finditer(r'"path"\s+"([^"]+)"', folders.read_text(encoding="utf-8")):
                libraries.append(Path(match.group(1)))
        except OSError:
            pass
    for library in libraries:
        if library.is_dir():
            add_mount(mounts, library, str(library))
    add_mount(mounts, "/dev/input", "/dev/input")
    hostname = sanitize_hostname(f"{prefix}-steam")
    env_list = [
        "PROTON_LOG=1",
        "RUN_SWAY=true",
        "STEAM_STARTUP_FLAGS=-bigpicture",
        "SWAY_STOP_ON_APP_EXIT=yes",
        "GOW_REQUIRED_DEVICES=/dev/uinput /dev/input/* /dev/dri/* /dev/nvidia*",
    ]
    return {
        "name": "WolfSteam",
        "title": "Steam",
        "icon": "https://games-on-whales.github.io/wildlife/apps/steam/assets/icon.png",
        "image": "ghcr.io/games-on-whales/steam:fedora",
        "hostname": hostname,
        "mounts": mounts,
        "devices": ["/dev/uinput:/dev/uinput:rwm"],
        "env": env_list,
        "base": base_json(
            hostname,
            ["SYS_ADMIN", "SYS_NICE", "SYS_PTRACE", "NET_RAW", "MKNOD", "NET_ADMIN"],
        ),
    }


def lutris_app(env: dict[str, str], home: Path, prefix: str) -> dict | None:
    if not (shutil.which("lutris") or (home / ".local/share/lutris").is_dir()):
        return None
    mounts: list[str] = []
    mapping = [
        (home / ".local/share/lutris", "/home/retro/.local/share/lutris", True),
        (home / ".config/lutris", "/home/retro/.config/lutris", True),
        (home / ".cache/lutris", "/home/retro/.cache/lutris", True),
        (home / ".local/share/umu", "/home/retro/.local/share/umu", True),
        (home / ".local/share/Steam", str(home / ".local/share/Steam"), False),
        (home / "Games", str(home / "Games"), False),
    ]
    for src, dst, require_dir in mapping:
        if require_dir and not src.is_dir():
            continue
        if not require_dir and not src.exists():
            continue
        add_mount(mounts, src, dst)
    hostname = sanitize_hostname(f"{prefix}-lutris")
    image = env.get("LUTRIS_IMAGE", "").strip() or "ghcr.io/games-on-whales/lutris:fedora"
    return {
        "name": "WolfLutris",
        "title": "Lutris",
        "icon": "https://games-on-whales.github.io/wildlife/apps/lutris/assets/icon.png",
        "image": image,
        "hostname": hostname,
        "mounts": mounts,
        "devices": [],
        "env": [
            "RUN_SWAY=true",
            "GOW_REQUIRED_DEVICES=/dev/input/* /dev/dri/* /dev/nvidia*",
        ],
        "base": base_json(
            hostname,
            ["SYS_ADMIN", "SYS_NICE", "SYS_PTRACE", "NET_RAW", "MKNOD", "NET_ADMIN"],
            nofile=524288,
        ),
    }


def heroic_app(env: dict[str, str], home: Path, prefix: str) -> dict | None:
    if not (shutil.which("heroic") or (home / ".config/heroic").is_dir()):
        return None
    mounts: list[str] = []
    mapping = [
        (home / ".config/heroic", "/home/retro/.config/heroic", True),
        (home / "Games", str(home / "Games"), False),
    ]
    for src, dst, require_dir in mapping:
        if require_dir and not src.is_dir():
            continue
        if not require_dir and not src.exists():
            continue
        add_mount(mounts, src, dst)
    hostname = sanitize_hostname(f"{prefix}-heroic")
    image = env.get("HEROIC_IMAGE", "").strip() or "ghcr.io/games-on-whales/heroic-games-launcher:edge"
    return {
        "name": "WolfHeroic",
        "title": "Heroic",
        "icon": "https://games-on-whales.github.io/wildlife/apps/heroic-games-launcher/assets/icon.png",
        "image": image,
        "hostname": hostname,
        "mounts": mounts,
        "devices": [],
        "env": [
            "RUN_SWAY=true",
            "GOW_REQUIRED_DEVICES=/dev/input/* /dev/dri/* /dev/nvidia*",
        ],
        "base": base_json(
            hostname,
            ["SYS_ADMIN", "SYS_NICE", "SYS_PTRACE", "NET_RAW", "MKNOD", "NET_ADMIN"],
            nofile=524288,
        ),
    }


def default_gstreamer_section() -> str:
    template = DEFAULT_TEMPLATE.read_text(encoding="utf-8")
    marker = template.find(GSTREAMER_MARKER)
    if marker == -1:
        raise RuntimeError(f"Wolf config template has no Gstreamer section: {DEFAULT_TEMPLATE}")
    return template[marker:].rstrip("\n") + "\n"


def default_config(block: str) -> str:
    return (
        "# Managed by Kytkin stream service.\n"
        "config_version = 7\n"
        "hostname = 'Wolf'\n"
        f"uuid = {q(str(uuid.uuid4()))}\n"
        "paired_clients = []\n\n"
        "[[profiles]]\n"
        "id = 'moonlight-profile-id'\n\n"
        f"{BEGIN}\n{block}{END}\n\n"
        f"{default_gstreamer_section()}"
    )


def update_config(block: str) -> None:
    CONFIG.parent.mkdir(parents=True, exist_ok=True)
    if not CONFIG.exists():
        text = default_config(block)
    else:
        text = CONFIG.read_text(encoding="utf-8")
        # Remove a legacy single-app block from older Kytkin installs.
        text = re.sub(r"\s*# kytkin-steam-begin.*?# kytkin-steam-end", "", text, flags=re.S)
        pattern = re.compile(r"^[ \t]*" + re.escape(BEGIN) + r".*?^[ \t]*" + re.escape(END) + r"[^\n]*\n?", re.S | re.M)
        if pattern.search(text):
            text = pattern.sub(lambda _m: f"{BEGIN}\n{block}{END}\n", text, count=1)
        else:
            lines = text.splitlines(keepends=True)
            insert_at = None
            for i, line in enumerate(lines):
                if line.strip() in ("id = 'moonlight-profile-id'", 'id = "moonlight-profile-id"'):
                    insert_at = i + 1
                    break
            section = f"\n{BEGIN}\n{block}{END}\n"
            if insert_at is None:
                text = text.rstrip("\n") + "\n\n[[profiles]]\nid = 'moonlight-profile-id'\n" + section
            else:
                lines.insert(insert_at, section)
                text = "".join(lines)
    if "[gstreamer]" not in text and "[[gstreamer." not in text:
        text = text.rstrip("\n") + "\n\n" + default_gstreamer_section()
    if tomllib is not None:
        try:
            parsed = tomllib.loads(text)
        except Exception as exc:
            sys.exit(f"refusing to write invalid Wolf config: {exc}")
        profile = next((p for p in parsed.get("profiles", []) if p.get("id") == "moonlight-profile-id"), None)
        if not profile or not profile.get("apps"):
            sys.exit("generated Wolf config has no apps in moonlight-profile-id")
        video = parsed.get("gstreamer", {}).get("video", {})
        if not video.get("h264_encoders"):
            sys.exit("generated Wolf config has no H.264 encoders")
    tmp = CONFIG.with_suffix(".toml.tmp")
    tmp.write_text(text, encoding="utf-8")
    os.replace(tmp, CONFIG)


def main() -> int:
    env_file = sys.argv[1] if len(sys.argv) > 1 else None
    env = read_env(env_file)
    home = find_host_home()
    prefix = sanitize_hostname(env.get("KYTKIN_WOLF_HOSTNAME_PREFIX", "kytkin"))
    apps = []
    steam = steam_app(env, home, prefix, env_file)
    if steam:
        apps.append(steam)
    for builder in (lutris_app, heroic_app):
        app = builder(env, home, prefix)
        if app:
            apps.append(app)
    if not apps:
        print(f"no supported game launchers found under {home}", file=sys.stderr)
        return 1
    block = "".join(app_block(app) for app in apps)
    update_config(block)
    print(f"configured Wolf apps: {', '.join(a['name'] for a in apps)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
