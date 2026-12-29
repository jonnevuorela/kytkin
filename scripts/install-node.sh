#!/usr/bin/env bash
# Install or update the Kytkin Node on the managed machine.
# Run as root from a Kytkin checkout or pass --binary /path/to/kytkin-node.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BINARY=""
NO_RESTART=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-node.sh [--binary PATH] [--no-restart]

Installs /usr/local/bin/kytkin-node, the service catalog and the
kytkin-node systemd unit. Existing /etc/kytkin/node.env and installed
services under /etc/kytkin/services are kept.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --binary) [ "$#" -ge 2 ] || { echo "--binary needs a path" >&2; exit 2; }; BINARY=$2; shift 2 ;;
    --no-restart) NO_RESTART=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "run as root: sudo $0 $*" >&2; exit 1; }

if [ -z "$BINARY" ]; then
  if [ -x "$ROOT/bin/kytkin-node" ]; then
    BINARY="$ROOT/bin/kytkin-node"
  else
    echo "bin/kytkin-node not found; run 'make build-go' first or pass --binary PATH" >&2
    exit 1
  fi
fi
[ -f "$BINARY" ] || { echo "binary not found: $BINARY" >&2; exit 1; }

echo "==> installing /usr/local/bin/kytkin-node"
install -d -m 0755 /usr/local/bin
tmp="/usr/local/bin/.kytkin-node.new.$$"
cp "$BINARY" "$tmp"
chmod 0755 "$tmp"
mv -f "$tmp" /usr/local/bin/kytkin-node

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
install -m 0644 "$ROOT/deploy/systemd/kytkin-node.service" /etc/systemd/system/kytkin-node.service
install -d -m 0750 /etc/kytkin /etc/kytkin/services
install -d -m 0755 /var/lib/kytkin
systemctl daemon-reload

if [ ! -f /etc/kytkin/node.env ]; then
  install -m 0600 "$ROOT/deploy/env/node.env.example" /etc/kytkin/node.env
  echo
  echo "Created /etc/kytkin/node.env from the example."
  echo "Edit KYTKIN_HUB_URL and KYTKIN_TOKEN, then run:"
  echo "  sudo systemctl enable --now kytkin-node"
  exit 0
fi

if ! command -v docker >/dev/null 2>&1; then
  echo "warning: docker is not installed; services cannot run" >&2
fi

if [ "$NO_RESTART" -eq 0 ]; then
  echo "==> enabling and restarting kytkin-node"
  systemctl enable kytkin-node >/dev/null 2>&1 || true
  systemctl restart kytkin-node
  sleep 1
  if ! systemctl is-active --quiet kytkin-node; then
    echo "kytkin-node failed to start; inspect: journalctl -u kytkin-node -n 80 --no-pager" >&2
    exit 1
  fi
  echo "kytkin-node active, version $(/usr/local/bin/kytkin-node --version 2>/dev/null || echo unknown)"
else
  echo "Installed (--no-restart). Run: sudo systemctl restart kytkin-node"
fi
