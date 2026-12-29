#!/usr/bin/env bash
# Install or update the Kytkin Hub, web panel and bundled service catalog.
# Run as root from a Kytkin checkout.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BINARY=""
WEB_DIR=""
NO_RESTART=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-hub.sh [--binary PATH] [--web-dir DIR] [--no-restart]

Installs /usr/local/bin/kytkin-hub, /usr/local/share/kytkin/web,
/usr/local/share/kytkin/catalog, the kytkin system user and the
kytkin-hub systemd unit. Keeps an existing /etc/kytkin/hub.env.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --binary) [ "$#" -ge 2 ] || { echo "--binary needs a path" >&2; exit 2; }; BINARY=$2; shift 2 ;;
    --web-dir) [ "$#" -ge 2 ] || { echo "--web-dir needs a path" >&2; exit 2; }; WEB_DIR=$2; shift 2 ;;
    --no-restart) NO_RESTART=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "run as root: sudo $0 $*" >&2; exit 1; }

if [ -z "$BINARY" ]; then
  if [ -x "$ROOT/bin/kytkin-hub" ]; then
    BINARY="$ROOT/bin/kytkin-hub"
  else
    echo "bin/kytkin-hub not found; run 'make build-go' first or pass --binary PATH" >&2
    exit 1
  fi
fi
[ -f "$BINARY" ] || { echo "binary not found: $BINARY" >&2; exit 1; }
if [ -z "$WEB_DIR" ] && [ -f "$ROOT/client/web/dist/index.html" ]; then
  WEB_DIR="$ROOT/client/web/dist"
fi

echo "==> installing /usr/local/bin/kytkin-hub"
install -d -m 0755 /usr/local/bin
tmp="/usr/local/bin/.kytkin-hub.new.$$"
cp "$BINARY" "$tmp"
chmod 0755 "$tmp"
mv -f "$tmp" /usr/local/bin/kytkin-hub

if ! getent group kytkin >/dev/null; then
  groupadd --system kytkin
fi
if ! id -u kytkin >/dev/null 2>&1; then
  useradd --system --gid kytkin --home-dir /var/lib/kytkin --shell /usr/sbin/nologin --create-home kytkin
fi
install -d -m 0750 -o kytkin -g kytkin /var/lib/kytkin

if [ -n "$WEB_DIR" ] && [ -f "$WEB_DIR/index.html" ]; then
  echo "==> installing web panel from $WEB_DIR"
  install -d -m 0755 /usr/local/share/kytkin
  rm -rf /usr/local/share/kytkin/web.new /usr/local/share/kytkin/web.old
  install -d -m 0755 /usr/local/share/kytkin/web.new
  cp -a "$WEB_DIR/." /usr/local/share/kytkin/web.new/
  chmod -R a+rX /usr/local/share/kytkin/web.new
  if [ -d /usr/local/share/kytkin/web ]; then
    mv /usr/local/share/kytkin/web /usr/local/share/kytkin/web.old
  fi
  mv /usr/local/share/kytkin/web.new /usr/local/share/kytkin/web
  rm -rf /usr/local/share/kytkin/web.old
else
  echo "warning: web panel not found; run 'make build-web' or pass --web-dir DIR" >&2
fi

if [ -d "$ROOT/services" ]; then
  echo "==> installing service catalog"
  install -d -m 0755 /usr/local/share/kytkin/catalog
  rm -rf /usr/local/share/kytkin/catalog.new
  install -d -m 0755 /usr/local/share/kytkin/catalog.new
  for dir in "$ROOT"/services/*/; do
    [ -f "$dir/compose.yaml" ] || continue
    cp -a "$dir" "/usr/local/share/kytkin/catalog.new/$(basename "$dir")"
  done
  chmod -R a+rX /usr/local/share/kytkin/catalog.new
  rm -rf /usr/local/share/kytkin/catalog.old
  if [ -d /usr/local/share/kytkin/catalog ]; then
    mv /usr/local/share/kytkin/catalog /usr/local/share/kytkin/catalog.old
  fi
  mv /usr/local/share/kytkin/catalog.new /usr/local/share/kytkin/catalog
  rm -rf /usr/local/share/kytkin/catalog.old
fi

echo "==> installing systemd unit"
install -m 0644 "$ROOT/deploy/systemd/kytkin-hub.service" /etc/systemd/system/kytkin-hub.service
install -d -m 0750 /etc/kytkin
systemctl daemon-reload

if [ ! -f /etc/kytkin/hub.env ]; then
  install -m 0640 -g kytkin "$ROOT/deploy/env/hub.env.example" /etc/kytkin/hub.env
  echo
  echo "Created /etc/kytkin/hub.env from the example."
  echo "Edit KYTKIN_TOKEN, KYTKIN_NODE_MAC, KYTKIN_WOL_TARGET and the listen address, then run:"
  echo "  sudo systemctl enable --now kytkin-hub"
  exit 0
fi

chgrp kytkin /etc/kytkin/hub.env 2>/dev/null || true
chmod 0640 /etc/kytkin/hub.env 2>/dev/null || true

if [ "$NO_RESTART" -eq 0 ]; then
  echo "==> enabling and restarting kytkin-hub"
  systemctl enable kytkin-hub >/dev/null 2>&1 || true
  systemctl restart kytkin-hub
  sleep 1
  if ! systemctl is-active --quiet kytkin-hub; then
    echo "kytkin-hub failed to start; inspect: journalctl -u kytkin-hub -n 80 --no-pager" >&2
    exit 1
  fi
  echo "kytkin-hub active, version $(/usr/local/bin/kytkin-hub --version 2>/dev/null || echo unknown)"
else
  echo "Installed (--no-restart). Run: sudo systemctl restart kytkin-hub"
fi
