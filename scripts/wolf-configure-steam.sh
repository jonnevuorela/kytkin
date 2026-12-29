#!/usr/bin/env bash
# Add or update a direct Steam Big Picture app in Wolf's default Moonlight
# profile. Uses Sway with a bar-less Sway config and shares the host Steam
# library, config and userdata. Existing config, paired_clients, certificates
# and other profiles are preserved; a timestamped backup is written first.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
CONFIG=${KYTKIN_WOLF_CONFIG:-/etc/wolf/cfg/config.toml}
WOLF_ENV=${KYTKIN_WOLF_ENV:-/etc/kytkin/wolf.env}
COMPOSE=${KYTKIN_WOLF_COMPOSE:-/etc/kytkin/wolf/compose.yaml}
SWAY_CONF=${KYTKIN_SWAY_CONF:-/etc/wolf/sway-steam.conf}
WATCH_SCRIPT=${KYTKIN_SWAY_WATCH:-/etc/wolf/kytkin-sway-watch.py}
STEAM_LIBRARY=${KYTKIN_STEAM_LIBRARY:-}
RESTART=1
DRY_RUN=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/wolf-configure-steam.sh [--steam-library PATH]
                                            [--config PATH] [--dry-run]
                                            [--no-restart]

Adds a direct "Steam" app (Sway + Steam Big Picture, without the Waybar bar)
to the moonlight-profile-id profile in /etc/wolf/cfg/config.toml. Other
profiles, paired clients and certificates are left untouched.

HOST can be set with --steam-library or KYTKIN_STEAM_LIBRARY. If omitted, the
script reads WOLF_STEAM_LIBRARY from /etc/kytkin/wolf.env and finally looks for
/home/*/.local/share/Steam. The host's Steam steamapps, config, userdata and
any extra library paths from libraryfolders.vdf are mounted into the Steam
container so it uses the same account and installed games as the desktop.
The script also installs deploy/wolf/sway-steam.conf to /etc/wolf/sway-steam.conf.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --steam-library)
      [ "$#" -ge 2 ] || { echo "--steam-library needs a path" >&2; exit 2; }
      STEAM_LIBRARY=$2
      shift 2
      ;;
    --config)
      [ "$#" -ge 2 ] || { echo "--config needs a path" >&2; exit 2; }
      CONFIG=$2
      shift 2
      ;;
    --dry-run) DRY_RUN=1; shift ;;
    --no-restart) RESTART=0; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "run as root: sudo $0 $*" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "python3 is required" >&2; exit 1; }

if [ -z "$STEAM_LIBRARY" ] && [ -r "$WOLF_ENV" ]; then
  STEAM_LIBRARY=$(awk -F= '/^[[:space:]]*WOLF_STEAM_LIBRARY=/{sub(/^[^=]*=/, ""); print; exit}' "$WOLF_ENV" | tr -d '"\r' | xargs || true)
fi
if [ -z "$STEAM_LIBRARY" ]; then
  for candidate in /home/*/.local/share/Steam; do
    [ -d "$candidate/steamapps" ] || continue
    STEAM_LIBRARY=$candidate
    break
  done
fi

STEAM_ROOT=""
STEAMAPPS=""
if [ -n "$STEAM_LIBRARY" ]; then
  if [ -d "$STEAM_LIBRARY/steamapps" ]; then
    STEAM_ROOT=$STEAM_LIBRARY
    STEAMAPPS="$STEAM_LIBRARY/steamapps"
  elif [ "$(basename "$STEAM_LIBRARY")" = "steamapps" ] && [ -d "$STEAM_LIBRARY" ]; then
    STEAMAPPS=$STEAM_LIBRARY
    STEAM_ROOT=$(dirname "$STEAM_LIBRARY")
  fi
  if [ -z "$STEAMAPPS" ] || [ ! -d "$STEAMAPPS" ]; then
    echo "warning: Steam library directory does not exist: $STEAM_LIBRARY/steamapps" >&2
    echo "         continuing without the host Steam library/config mounts" >&2
    STEAM_ROOT=""
    STEAMAPPS=""
  fi
fi

if [ "$DRY_RUN" -eq 0 ] && [ ! -e /dev/uinput ]; then
  echo "/dev/uinput is missing; load the module first: sudo modprobe uinput" >&2
  exit 1
fi

if [ "$DRY_RUN" -eq 0 ] && [ -f "$ROOT/deploy/wolf/sway-steam.conf" ]; then
  install -d -m 0755 "$(dirname "$SWAY_CONF")" "$(dirname "$WATCH_SCRIPT")"
  install -m 0644 "$ROOT/deploy/wolf/sway-steam.conf" "$SWAY_CONF"
  install -m 0755 "$ROOT/deploy/wolf/kytkin-sway-watch.py" "$WATCH_SCRIPT"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  echo "==> preview $CONFIG (Steam root: ${STEAM_ROOT:-none}, Sway config: $SWAY_CONF)" >&2
else
  echo "==> configuring $CONFIG (Steam root: ${STEAM_ROOT:-none}, Sway config: $SWAY_CONF)"
fi

python3 - "$CONFIG" "$STEAM_ROOT" "$SWAY_CONF" "$WATCH_SCRIPT" "$DRY_RUN" <<'PY'
import datetime
import json
import os
import re
import shutil
import sys
import uuid

config_path, steam_root, sway_conf, watch_script, dry_run = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5] == "1"
try:
    import tomllib
except ImportError:
    tomllib = None

def q(value):
    if "'" not in value and "\n" not in value:
        return "'" + value + "'"
    return json.dumps(value)

base = '''{
  "HostConfig": {
    "IpcMode": "host",
    "CapAdd": ["SYS_ADMIN", "SYS_NICE", "SYS_PTRACE", "NET_RAW", "MKNOD", "NET_ADMIN"],
    "SecurityOpt": ["seccomp=unconfined", "apparmor=unconfined"],
    "Ulimits": [{"Name":"nofile", "Hard":10240, "Soft":10240}],
    "Privileged": false,
    "DeviceCgroupRules": ["c 13:* rmw", "c 244:* rmw"]
  }
}'''

mount_entries: list[str] = []

def add_mount(source: str, target: str, mode: str = "rw") -> None:
    entry = f"{source}:{target}:{mode}"
    if entry not in mount_entries:
        mount_entries.append(entry)

steamapps = os.path.join(steam_root, "steamapps") if steam_root else ""
if steam_root and os.path.isdir(steamapps):
    add_mount(steamapps, "/home/retro/.local/share/Steam/steamapps")

    # Share the same Steam account/config and userdata as the desktop.
    for sub in ("config", "userdata"):
        path = os.path.join(steam_root, sub)
        if os.path.isdir(path):
            add_mount(path, f"/home/retro/.local/share/Steam/{sub}")
    local_vdf = os.path.join(steam_root, "local.vdf")
    if os.path.isfile(local_vdf):
        add_mount(local_vdf, "/home/retro/.local/share/Steam/local.vdf")

    # Keep every library path from libraryfolders.vdf valid inside the container
    # by mounting the library root at the same absolute path.
    libraries = [steam_root]
    folders = os.path.join(steamapps, "libraryfolders.vdf")
    if os.path.isfile(folders):
        try:
            with open(folders, encoding="utf-8") as fh:
                for match in re.finditer(r'"path"\s+"([^"]+)"', fh.read()):
                    libraries.append(match.group(1))
        except OSError:
            pass
    for library in libraries:
        if library and os.path.isdir(library) and library not in mount_entries:
            add_mount(library, library)

# Steam Input creates its own virtual pad through /dev/uinput. Wolf only
# injects the pads it creates itself, so pass the host input devices through to
# the Steam container (single-user machine; host desktop is stopped in STREAM).
add_mount("/dev/input", "/dev/input")
if sway_conf:
    add_mount(sway_conf, "/cfg/sway/config", "ro")
if watch_script:
    add_mount(watch_script, "/usr/local/bin/kytkin-sway-watch", "ro")

if mount_entries:
    mounts = "[\n" + "\n".join("            " + q(entry) + "," for entry in mount_entries) + "\n        ]"
else:
    mounts = "[]"

app_block = f"""    # kytkin-steam-begin (managed by scripts/wolf-configure-steam.sh)
    [[profiles.apps]]
    icon_png_path = 'https://games-on-whales.github.io/wildlife/apps/steam/assets/icon.png'
    start_virtual_compositor = true
    title = 'Steam'

        [profiles.apps.runner]
        base_create_json = '''{base}'''
        devices = ['/dev/uinput:/dev/uinput:rwm']
        env = [
            'PROTON_LOG=1',
            'RUN_SWAY=true',
            'STEAM_STARTUP_FLAGS=-bigpicture',
            'SWAY_STOP_ON_APP_EXIT=yes',
            'GOW_REQUIRED_DEVICES=/dev/uinput /dev/input/* /dev/dri/* /dev/nvidia*'
        ]
        image = 'ghcr.io/games-on-whales/steam:fedora'
        mounts = {mounts}
        name = 'WolfSteam'
        ports = []
        type = 'docker'
    # kytkin-steam-end
"""

def default_profile_text():
    return f"""# Written by Kytkin scripts/wolf-configure-steam.sh
config_version = 7
hostname = 'Wolf'
uuid = {q(str(uuid.uuid4()))}
paired_clients = []

[[profiles]]
id = 'moonlight-profile-id'

{app_block}
    [[profiles.apps]]
    icon_png_path = 'https://raw.githubusercontent.com/games-on-whales/wolf/refs/heads/stable/docs/images/test_ball_icon.png'
    start_audio_server = false
    start_virtual_compositor = false
    title = 'Test ball'

        [profiles.apps.audio]
        source = 'audiotestsrc wave=ticks is-live=true'

        [profiles.apps.runner]
        run_cmd = "sh -c \\"while :; do echo 'running...'; sleep 10; done\\""
        type = 'process'

        [profiles.apps.video]
        source = '''videotestsrc pattern=ball flip=true is-live=true !
video/x-raw, framerate={{fps}}/1
'''
"""

existing = os.path.exists(config_path)
if existing:
    with open(config_path, encoding="utf-8") as fh:
        text = fh.read()
    begin = "# kytkin-steam-begin"
    end = "# kytkin-steam-end"
    if begin in text and end in text:
        before, rest = text.split(begin, 1)
        _, after = rest.split(end, 1)
        # Keep the indentation/newline before the marker.
        before = before.rstrip("\n") + "\n"
        if after.startswith("\n"):
            after = after[1:]
        new_text = before + app_block + after
    else:
        lines = text.splitlines(keepends=True)
        insert_at = None
        for i, line in enumerate(lines):
            if line.strip() == "id = 'moonlight-profile-id'" or line.strip() == 'id = "moonlight-profile-id"':
                insert_at = i + 1
                break
        if insert_at is None:
            suffix = "\n[[profiles]]\nid = 'moonlight-profile-id'\n\n" + app_block
            new_text = text.rstrip("\n") + "\n" + suffix
        else:
            lines.insert(insert_at, "\n" + app_block)
            new_text = "".join(lines)
else:
    new_text = default_profile_text()

if tomllib is not None:
    try:
        parsed = tomllib.loads(new_text)
    except Exception as exc:
        sys.exit(f"refusing to write invalid TOML: {exc}")
    profiles = parsed.get("profiles") or []
    default_profile = next((p for p in profiles if p.get("id") == "moonlight-profile-id"), None)
    if not default_profile or not any(a.get("title") == "Steam" for a in default_profile.get("apps", [])):
        sys.exit("generated config has no Steam app in moonlight-profile-id profile")

if dry_run:
    sys.stdout.write(new_text)
    sys.exit(0)

os.makedirs(os.path.dirname(config_path), exist_ok=True)
if existing:
    stamp = datetime.datetime.now().strftime("%Y%m%d%H%M%S")
    backup = f"{config_path}.bak-{stamp}"
    shutil.copy2(config_path, backup)
    print(f"backup: {backup}")

tmp = config_path + ".tmp"
with open(tmp, "w", encoding="utf-8") as fh:
    fh.write(new_text)
if existing:
    shutil.copymode(config_path, tmp)
else:
    os.chmod(tmp, 0o644)
os.replace(tmp, config_path)
print(f"wrote {config_path} (Steam root: {steam_root or 'none'}, mounts: {len(mount_entries)})")

# Remove the empty ~/.steam/steam tree that older Kytkin configs created by
# bind-mounting into /home/retro/.steam/steam/steamapps. It makes Wolf's Steam
# image abort as a "legacy install". Only remove it when it contains no files
# or symlinks at all.
import glob
for pattern in ("/etc/wolf/*/Steam", "/etc/wolf/profile-data/*/WolfSteam"):
    for home in glob.glob(pattern):
        legacy = os.path.join(home, ".steam")
        if os.path.islink(legacy) or not os.path.isdir(legacy):
            continue
        only_dirs = True
        for walk_root, dirs, files in os.walk(legacy):
            if files:
                only_dirs = False
                break
            for d in dirs:
                if os.path.islink(os.path.join(walk_root, d)):
                    only_dirs = False
                    break
            if not only_dirs:
                break
        if only_dirs:
            shutil.rmtree(legacy)
            print(f"removed empty legacy steam directory: {legacy}")
        else:
            print(f"warning: {legacy} is a non-symlink directory with content; not removing it", file=sys.stderr)

# Pre-create the mount parent chain for known paired clients with the app user
# ownership so Docker does not create root-owned parents inside the app home.
if os.path.exists(config_path) and tomllib is not None:
    try:
        with open(config_path, "rb") as fh:
            parsed_cfg = tomllib.load(fh)
    except Exception:
        parsed_cfg = {}
    for client in parsed_cfg.get("paired_clients", []) or []:
        if not isinstance(client, dict):
            continue
        folder = str(client.get("app_state_folder") or "").strip()
        if not folder:
            continue
        settings = client.get("settings") if isinstance(client.get("settings"), dict) else {}
        uid = int(settings.get("run_uid", 1000) or 1000)
        gid = int(settings.get("run_gid", 1000) or 1000)
        for app_title in ("Steam",):
            base = os.path.join("/etc/wolf", folder, app_title)
            for rel in (
                "",
                ".local",
                ".local/share",
                ".local/share/Steam",
                ".local/share/Steam/steamapps",
                ".local/share/Steam/config",
                ".local/share/Steam/userdata",
            ):
                path = os.path.join(base, rel) if rel else base
                os.makedirs(path, exist_ok=True)
                try:
                    os.chown(path, uid, gid)
                except OSError:
                    pass
                os.chmod(path, 0o755)
PY

if [ "$DRY_RUN" -eq 1 ]; then
  exit 0
fi

if [ -n "$STEAMAPPS" ]; then
  owner=$(stat -c '%u:%g' "$STEAMAPPS" 2>/dev/null || true)
  if [ "$owner" != "1000:1000" ]; then
    echo "note: $STEAMAPPS is owned by ${owner:-unknown}; Wolf's Steam container expects uid:gid 1000:1000" >&2
  fi
fi

if [ "$RESTART" -eq 1 ] && command -v docker >/dev/null 2>&1 && [ -f "$COMPOSE" ] && [ -f "$WOLF_ENV" ]; then
  if [ "$(docker inspect -f '{{.State.Running}}' wolf 2>/dev/null || true)" = "true" ]; then
    echo "==> restarting Wolf to load the new config"
    docker compose --env-file "$WOLF_ENV" -f "$COMPOSE" restart wolf
    for _ in $(seq 1 30); do
      if curl -s -o /dev/null --max-time 1 http://127.0.0.1:47989/ 2>/dev/null; then
        echo "Wolf restarted and listens on HTTP 47989."
        break
      fi
      sleep 1
    done
  else
    echo "Wolf is not running; start it with: sudo scripts/wolf-pair.sh"
  fi
fi
