#!/usr/bin/env bash
# Enable persistent Wake-on-LAN magic packet support on the gaming machine.
# Run as root from a Kytkin checkout.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
IFACE=""
NO_PERSIST=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/enable-wol.sh [--iface NAME] [--no-persist]

Detects the interface used by the default route (or takes --iface), verifies
ethtool magic-packet support, applies `ethtool -s IFACE wol g` and installs
deploy/systemd/kytkin-wol@.service as kytkin-wol@IFACE.service.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --iface)
      [ "$#" -ge 2 ] || { echo "--iface needs an interface name" >&2; exit 2; }
      IFACE=$2
      shift 2
      ;;
    --no-persist)
      NO_PERSIST=1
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
command -v ethtool >/dev/null 2>&1 || { echo "ethtool is missing (Arch/CachyOS: sudo pacman -S ethtool)" >&2; exit 1; }

if [ -z "$IFACE" ]; then
  IFACE=$(ip route show default 2>/dev/null | awk '{for (i=1; i<=NF; i++) if ($i=="dev") {print $(i+1); exit}}')
fi
[ -n "$IFACE" ] || { echo "could not detect default-route interface; pass --iface NAME" >&2; exit 1; }
[ -d "/sys/class/net/$IFACE" ] || { echo "interface not found: $IFACE" >&2; exit 1; }

supports=$(ethtool "$IFACE" 2>/dev/null | awk -F: '/Supports Wake-on/ {gsub(/ /,"",$2); print $2}')
if [ -z "$supports" ]; then
  echo "could not read Wake-on capabilities for $IFACE (is it a physical NIC?)" >&2
  exit 1
fi
case "$supports" in
  *g*) ;;
  *)
    echo "interface $IFACE does not support magic-packet Wake-on-LAN (Supports Wake-on: $supports)" >&2
    exit 1
    ;;
esac

echo "==> enabling Wake-on-LAN magic packets on $IFACE"
ethtool -s "$IFACE" wol g
current=$(ethtool "$IFACE" 2>/dev/null | awk -F: '/^[[:space:]]*Wake-on:/ {gsub(/ /,"",$2); print $2}')
if [ "$current" != "g" ]; then
  echo "Wake-on is '$current' after applying wol g; check NIC driver/BIOS" >&2
  exit 1
fi
echo "Wake-on: $current"

if [ "$NO_PERSIST" -eq 0 ]; then
  echo "==> installing kytkin-wol@.service"
  install -m 0644 "$ROOT/deploy/systemd/kytkin-wol@.service" /etc/systemd/system/kytkin-wol@.service
  systemctl daemon-reload
  systemctl enable --now "kytkin-wol@${IFACE}.service"
  systemctl is-active --quiet "kytkin-wol@${IFACE}.service" || {
    echo "kytkin-wol@${IFACE}.service failed to start" >&2
    exit 1
  }
fi

mac=$(cat "/sys/class/net/$IFACE/address" 2>/dev/null || echo unknown)
cat <<EOF

Done.
NIC: $IFACE
MAC: $mac
Set in the master's /etc/kytkin/master.env:
  KYTKIN_SLAVE_MAC=$mac
  KYTKIN_WOL_TARGET=<directed broadcast of this subnet, e.g. 192.168.1.255:9>
Also enable Wake on LAN / ErP-disabled network power in BIOS/UEFI.
EOF
