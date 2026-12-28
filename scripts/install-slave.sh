#!/usr/bin/env bash
# Install or update the Kytkin slave on the gaming machine.
# Run as root from a Kytkin checkout after building bin/kytkin-slave (make build-go),
# or pass --binary /path/to/kytkin-slave. Existing /etc/kytkin/slave.env is kept.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BINARY=""
NO_RESTART=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-slave.sh [--binary PATH] [--no-restart]

Installs /usr/local/bin/kytkin-slave atomically, the systemd unit, udev rules
and the uinput/uhid modules-load entry. Starts/restarts kytkin-slave when
/etc/kytkin/slave.env exists.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --binary)
      [ "$#" -ge 2 ] || { echo "--binary needs a path" >&2; exit 2; }
      BINARY=$2
      shift 2
      ;;
    --no-restart)
      NO_RESTART=1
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

if [ -z "$BINARY" ]; then
  if [ -x "$ROOT/bin/kytkin-slave" ]; then
    BINARY="$ROOT/bin/kytkin-slave"
  elif command -v go >/dev/null 2>&1; then
    BINARY=$(mktemp -d)/kytkin-slave
    trap 'rm -rf "$(dirname "$BINARY")"' EXIT
    echo "==> building kytkin-slave"
    (cd "$ROOT/slave" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${KYTKIN_VERSION:-dev}" -o "$BINARY" .)
  else
    echo "kytkin-slave binary not found; run 'make build-go' first or pass --binary PATH" >&2
    exit 1
  fi
fi

[ -f "$BINARY" ] || { echo "binary not found: $BINARY" >&2; exit 1; }

install_dir=/usr/local/bin
service_file=/etc/systemd/system/kytkin-slave.service
rules_file=/etc/udev/rules.d/70-kytkin.rules

echo "==> installing $BINARY -> $install_dir/kytkin-slave"
install -d -m 0755 "$install_dir"
tmp="$install_dir/.kytkin-slave.new.$$"
cp "$BINARY" "$tmp"
chmod 0755 "$tmp"
mv -f "$tmp" "$install_dir/kytkin-slave"

echo "==> installing systemd unit and udev rule"
install -d -m 0755 /etc/systemd/system /etc/udev/rules.d /etc/modules-load.d
install -m 0644 "$ROOT/deploy/systemd/kytkin-slave.service" "$service_file"
install -m 0644 "$ROOT/deploy/udev/70-kytkin.rules" "$rules_file"
printf '%s\n' uinput uhid > /etc/modules-load.d/kytkin.conf

if command -v modprobe >/dev/null 2>&1; then
  modprobe uinput 2>/dev/null || true
  modprobe uhid 2>/dev/null || true
fi
if command -v udevadm >/dev/null 2>&1; then
  udevadm control --reload-rules 2>/dev/null || true
  udevadm trigger 2>/dev/null || true
fi

install -d -m 0750 /etc/kytkin
systemctl daemon-reload

if [ ! -f /etc/kytkin/slave.env ]; then
  echo
  echo "Installed, but /etc/kytkin/slave.env is missing."
  echo "Create it from deploy/env/slave.env.example, then run:"
  echo "  sudo systemctl enable --now kytkin-slave"
  exit 0
fi

if [ "$NO_RESTART" -eq 0 ]; then
  echo "==> enabling and restarting kytkin-slave"
  systemctl enable kytkin-slave >/dev/null 2>&1 || true
  systemctl restart kytkin-slave
  sleep 1
  systemctl is-active --quiet kytkin-slave || {
    echo "kytkin-slave failed to start; inspect:" >&2
    echo "  journalctl -u kytkin-slave -n 80 --no-pager" >&2
    exit 1
  }
  echo "kytkin-slave active, version $(/usr/local/bin/kytkin-slave --version 2>/dev/null || echo unknown)"
  echo "recent log:"
  journalctl -u kytkin-slave -n 4 --no-pager 2>/dev/null | tail -4 || true
else
  echo "Installed (--no-restart). Run: sudo systemctl restart kytkin-slave"
fi
