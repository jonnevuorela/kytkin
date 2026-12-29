#!/usr/bin/env bash
# Remove the Kytkin Node installation, its service files and host integration.
set -Eeuo pipefail

UNIT_FILE=/etc/systemd/system/kytkin-node.service
BIN_TARGET=/usr/local/bin/kytkin-node
CATALOG_TARGET=/usr/local/share/kytkin/catalog
SHARE_DIR=/usr/local/share/kytkin
ENV_FILE=/etc/kytkin/node.env
SERVICES_DIR=/etc/kytkin/services
STATE_DIR=/var/lib/kytkin

fail() { echo "error: $*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || fail "run as root: sudo $0"
for cmd in rm rmdir systemctl; do
  command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done

echo "Uninstalling Kytkin Node..."

if [ -d "$SERVICES_DIR" ] && command -v docker >/dev/null 2>&1; then
  for dir in "$SERVICES_DIR"/*/; do
    [ -f "$dir/compose.yaml" ] || continue
    name=$(basename "$dir")
    docker compose -p "kytkin-$name" --env-file "$dir/.env" -f "$dir/compose.yaml" \
      down --remove-orphans >/dev/null 2>&1 || true
  done
fi

if command -v systemctl >/dev/null 2>&1; then
  systemctl stop kytkin-node >/dev/null 2>&1 || true
  systemctl disable kytkin-node >/dev/null 2>&1 || true
fi
if command -v pkill >/dev/null 2>&1; then
  pkill -x kytkin-node >/dev/null 2>&1 || true
fi

rm -f "$UNIT_FILE" /etc/systemd/system/multi-user.target.wants/kytkin-node.service
if command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl reset-failed kytkin-node >/dev/null 2>&1 || true
fi

rm -f "$BIN_TARGET"
rm -rf "$CATALOG_TARGET"
rmdir "$SHARE_DIR" 2>/dev/null || true

rm -rf "$SERVICES_DIR"
rm -f "$ENV_FILE"
rmdir /etc/kytkin 2>/dev/null || true

rm -f "$STATE_DIR/services.json" "$STATE_DIR/seeded-v1" "$STATE_DIR/screensaver-inhibit.py"
rmdir "$STATE_DIR" 2>/dev/null || true

rm -f /etc/udev/rules.d/70-kytkin.rules /etc/udev/rules.d/85-wolf.rules
rm -f /etc/modules-load.d/kytkin.conf
rm -f /etc/mkinitcpio.conf.d/99-kytkin-tpm.conf
rm -rf /etc/wolf

if command -v udevadm >/dev/null 2>&1; then
  udevadm control --reload-rules >/dev/null 2>&1 || true
fi

rm -f /usr/local/bin/.kytkin-node.new.* "${ENV_FILE}".* 2>/dev/null || true

echo "Kytkin Node removed."
