#!/usr/bin/env bash
# Install Wolf's compose file, env template, udev rules and modules-load entry.
# Run as root on the gaming machine from a Kytkin checkout.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
INSTALL_GREETD_STOP=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-wolf.sh [--greetd]

Installs:
  /etc/kytkin/wolf/compose.yaml
  /etc/kytkin/wolf.env                 (from deploy/wolf/wolf.env.example, only if missing)
  /etc/udev/rules.d/85-wolf.rules      (virtual controller isolation)
  /etc/wolf/sway-steam.conf            (bar-less stacked Sway config for direct Steam)
  /etc/wolf/kytkin-sway-watch.py       (Sway focus/controller-cycle helper)
  /etc/modules-load.d/kytkin.conf      (uinput, uhid)
and reloads udev. --greetd also installs /usr/local/sbin/kytkin-stop-desktop
for Omarchy/greetd desktops.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --greetd)
      INSTALL_GREETD_STOP=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "run as root: sudo $0 $*" >&2; exit 1; }

echo "==> installing Wolf compose and env template"
install -d -m 0750 /etc/kytkin /etc/kytkin/wolf
install -m 0644 "$ROOT/deploy/wolf/compose.yaml" /etc/kytkin/wolf/compose.yaml
install -d -m 0755 /etc/wolf
install -m 0644 "$ROOT/deploy/wolf/sway-steam.conf" /etc/wolf/sway-steam.conf
install -m 0755 "$ROOT/deploy/wolf/kytkin-sway-watch.py" /etc/wolf/kytkin-sway-watch.py
if [ ! -f /etc/kytkin/wolf.env ]; then
  install -m 0640 "$ROOT/deploy/wolf/wolf.env.example" /etc/kytkin/wolf.env
  echo "created /etc/kytkin/wolf.env from template; edit WOLF_STEAM_LIBRARY and GPU settings"
else
  echo "keeping existing /etc/kytkin/wolf.env"
fi

echo "==> installing udev rules and modules"
install -d -m 0755 /etc/udev/rules.d /etc/modules-load.d /etc/wolf
install -m 0644 "$ROOT/deploy/udev/70-kytkin.rules" /etc/udev/rules.d/70-kytkin.rules
install -m 0644 "$ROOT/deploy/wolf/85-wolf.rules" /etc/udev/rules.d/85-wolf.rules
printf '%s\n' uinput uhid > /etc/modules-load.d/kytkin.conf
if command -v modprobe >/dev/null 2>&1; then
  modprobe uinput 2>/dev/null || true
  modprobe uhid 2>/dev/null || true
fi
if command -v udevadm >/dev/null 2>&1; then
  udevadm control --reload-rules 2>/dev/null || true
  udevadm trigger 2>/dev/null || true
fi

if [ "$INSTALL_GREETD_STOP" -eq 1 ]; then
  echo "==> installing /usr/local/sbin/kytkin-stop-desktop for greetd"
  install -d -m 0755 /usr/local/sbin
  install -m 0755 "$ROOT/deploy/scripts/kytkin-stop-desktop-greetd.sh" /usr/local/sbin/kytkin-stop-desktop
fi

if command -v docker >/dev/null 2>&1; then
  if ! systemctl is-active --quiet docker 2>/dev/null; then
    echo "warning: docker is not active; run: sudo systemctl enable --now docker" >&2
  fi
else
  echo "warning: docker is not installed" >&2
fi

cat <<'EOF'

Next steps:
  1. Edit /etc/kytkin/wolf.env (WOLF_STEAM_LIBRARY, GPU render node).
  2. Configure the direct Steam Big Picture app:
       sudo scripts/wolf-configure-steam.sh --steam-library /path/to/Steam
  3. Pair Moonlight in desktop mode:
       sudo scripts/wolf-pair.sh
  4. Configure /etc/kytkin/slave.env and install the slave:
       sudo scripts/install-slave.sh --binary bin/kytkin-slave
EOF
