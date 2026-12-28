#!/usr/bin/env bash
# Install or update the Kytkin master and web client on the homelab server.
# Run as root from a Kytkin checkout. Existing /etc/kytkin/master.env is kept.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BINARY=""
WEB_DIR=""
DECKY_DIR=""
NO_RESTART=0

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-master.sh [--binary PATH] [--web-dir DIR]
                                      [--decky-dir DIR] [--no-restart]

Installs /usr/local/bin/kytkin-master atomically, the systemd unit and creates
the kytkin system user if needed.
--web-dir should contain the built PWA (client/web/dist).
--decky-dir should contain index.json, versions.json and kytkin-decky.zip
from scripts/publish-decky-store.sh.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --binary)
      [ "$#" -ge 2 ] || { echo "--binary needs a path" >&2; exit 2; }
      BINARY=$2
      shift 2
      ;;
    --web-dir)
      [ "$#" -ge 2 ] || { echo "--web-dir needs a path" >&2; exit 2; }
      WEB_DIR=$2
      shift 2
      ;;
    --decky-dir)
      [ "$#" -ge 2 ] || { echo "--decky-dir needs a path" >&2; exit 2; }
      DECKY_DIR=$2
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
  if [ -x "$ROOT/bin/kytkin-master" ]; then
    BINARY="$ROOT/bin/kytkin-master"
  elif command -v go >/dev/null 2>&1; then
    BINARY=$(mktemp -d)/kytkin-master
    trap 'rm -rf "$(dirname "$BINARY")"' EXIT
    echo "==> building kytkin-master"
    (cd "$ROOT/master" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${KYTKIN_VERSION:-dev}" -o "$BINARY" .)
  else
    echo "kytkin-master binary not found; run 'make build-go' first or pass --binary PATH" >&2
    exit 1
  fi
fi
[ -f "$BINARY" ] || { echo "binary not found: $BINARY" >&2; exit 1; }

if [ -z "$WEB_DIR" ] && [ -f "$ROOT/client/web/dist/index.html" ]; then
  WEB_DIR="$ROOT/client/web/dist"
fi

echo "==> installing /usr/local/bin/kytkin-master"
install -d -m 0755 /usr/local/bin
tmp="/usr/local/bin/.kytkin-master.new.$$"
cp "$BINARY" "$tmp"
chmod 0755 "$tmp"
mv -f "$tmp" /usr/local/bin/kytkin-master

if ! getent group kytkin >/dev/null; then
  groupadd --system kytkin
fi
if ! id -u kytkin >/dev/null 2>&1; then
  useradd --system --gid kytkin --home-dir /var/lib/kytkin --shell /usr/sbin/nologin --create-home kytkin
fi
install -d -m 0750 -o kytkin -g kytkin /var/lib/kytkin

if [ -n "$WEB_DIR" ]; then
  if [ -f "$WEB_DIR/index.html" ]; then
    echo "==> installing web client from $WEB_DIR"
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
    echo "warning: --web-dir has no index.html; keeping existing web client" >&2
  fi
else
  echo "warning: no web build found; run 'make build-web' and pass --web-dir" >&2
fi

if [ -n "$DECKY_DIR" ]; then
  for f in index.json versions.json kytkin-decky.zip; do
    [ -f "$DECKY_DIR/$f" ] || { echo "missing $DECKY_DIR/$f" >&2; exit 1; }
  done
  echo "==> installing Decky store from $DECKY_DIR"
  install -d -m 0755 /usr/local/share/kytkin
  rm -rf /usr/local/share/kytkin/decky.new /usr/local/share/kytkin/decky.old
  install -d -m 0755 /usr/local/share/kytkin/decky.new
  cp -a "$DECKY_DIR/." /usr/local/share/kytkin/decky.new/
  chmod -R a+rX /usr/local/share/kytkin/decky.new
  if [ -d /usr/local/share/kytkin/decky ]; then
    mv /usr/local/share/kytkin/decky /usr/local/share/kytkin/decky.old
  fi
  mv /usr/local/share/kytkin/decky.new /usr/local/share/kytkin/decky
  rm -rf /usr/local/share/kytkin/decky.old
fi

echo "==> installing systemd unit"
install -m 0644 "$ROOT/deploy/systemd/kytkin-master.service" /etc/systemd/system/kytkin-master.service
install -d -m 0750 /etc/kytkin
systemctl daemon-reload

if [ ! -f /etc/kytkin/master.env ]; then
  echo
  echo "Installed, but /etc/kytkin/master.env is missing."
  echo "Create it from deploy/env/master.env.example, then run:"
  echo "  sudo systemctl enable --now kytkin-master"
  exit 0
fi

if [ "$NO_RESTART" -eq 0 ]; then
  echo "==> enabling and restarting kytkin-master"
  systemctl enable kytkin-master >/dev/null 2>&1 || true
  systemctl restart kytkin-master
  sleep 1
  systemctl is-active --quiet kytkin-master || {
    echo "kytkin-master failed to start; inspect:" >&2
    echo "  journalctl -u kytkin-master -n 80 --no-pager" >&2
    exit 1
  }
  echo "kytkin-master active, version $(/usr/local/bin/kytkin-master --version 2>/dev/null || echo unknown)"
else
  echo "Installed (--no-restart). Run: sudo systemctl restart kytkin-master"
fi
