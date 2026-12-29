#!/usr/bin/env bash
# Remove the Kytkin Hub installation and its files.
set -Eeuo pipefail

UNIT_FILE=/etc/systemd/system/kytkin-hub.service
BIN_TARGET=/usr/local/bin/kytkin-hub
WEB_TARGET=/usr/local/share/kytkin/web
CATALOG_TARGET=/usr/local/share/kytkin/catalog
SHARE_DIR=/usr/local/share/kytkin
ENV_FILE=/etc/kytkin/hub.env
STATE_FILE=/var/lib/kytkin/node-mac
STATE_DIR=/var/lib/kytkin

fail() { echo "error: $*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || fail "run as root: sudo $0"
for cmd in rm rmdir systemctl getent id; do
  command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done

echo "Uninstalling Kytkin Hub..."

if command -v systemctl >/dev/null 2>&1; then
  systemctl stop kytkin-hub >/dev/null 2>&1 || true
  systemctl disable kytkin-hub >/dev/null 2>&1 || true
fi
if command -v pkill >/dev/null 2>&1; then
  pkill -x kytkin-hub >/dev/null 2>&1 || true
fi

rm -f "$UNIT_FILE" /etc/systemd/system/multi-user.target.wants/kytkin-hub.service
if command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl reset-failed kytkin-hub >/dev/null 2>&1 || true
fi

rm -f "$BIN_TARGET"
rm -rf "$WEB_TARGET" "$CATALOG_TARGET"
rmdir "$SHARE_DIR" 2>/dev/null || true

rm -f "$ENV_FILE"
rmdir /etc/kytkin 2>/dev/null || true

rm -f "$STATE_FILE"
rmdir "$STATE_DIR" 2>/dev/null || true

if command -v userdel >/dev/null 2>&1 && id -u kytkin >/dev/null 2>&1; then
  userdel kytkin >/dev/null 2>&1 || true
fi
if command -v groupdel >/dev/null 2>&1 && getent group kytkin >/dev/null 2>&1; then
  groupdel kytkin >/dev/null 2>&1 || true
fi

rm -f /usr/local/bin/.kytkin-hub.new.* "${ENV_FILE}".* 2>/dev/null || true

echo "Kytkin Hub removed."
