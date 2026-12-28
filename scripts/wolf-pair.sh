#!/usr/bin/env bash
# Start Wolf while keeping the desktop active and print the Moonlight pairing
# URL from Wolf's logs. Pairing is persisted in /etc/wolf/cfg/config.toml.
set -euo pipefail

COMPOSE=${KYTKIN_WOLF_COMPOSE:-/etc/kytkin/wolf/compose.yaml}
ENV_FILE=${KYTKIN_WOLF_ENV:-/etc/kytkin/wolf.env}
MODE=watch
TIMEOUT=${KYTKIN_PAIR_TIMEOUT:-300}

usage() {
  cat <<'EOF'
Usage: sudo scripts/wolf-pair.sh [--start-only|--url|--stop] [--watch]

  (default)   start Wolf in desktop mode, then wait for Moonlight to request
              pairing and print the http://...:47989/pin/#... URL from logs
  --start-only  start Wolf in desktop mode and exit
  --url       print the latest pairing URL already present in Wolf's logs
  --stop      stop Wolf (docker compose down)
  --watch     wait up to KYTKIN_PAIR_TIMEOUT seconds for a pairing URL (default)
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --start-only) MODE=start; shift ;;
    --url) MODE=url; shift ;;
    --stop) MODE=stop; shift ;;
    --watch) MODE=watch; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "run as root: sudo $0 $*" >&2; exit 1; }
command -v docker >/dev/null 2>&1 || { echo "docker is missing" >&2; exit 1; }
[ -f "$COMPOSE" ] || { echo "missing $COMPOSE (run scripts/install-wolf.sh)" >&2; exit 1; }
[ -f "$ENV_FILE" ] || { echo "missing $ENV_FILE" >&2; exit 1; }

compose() {
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE" "$@"
}

running() {
  [ "$(docker inspect -f '{{.State.Running}}' wolf 2>/dev/null || true)" = "true" ]
}

wait_http_port() {
  for _ in $(seq 1 60); do
    if curl -s -o /dev/null --max-time 1 http://127.0.0.1:47989/ 2>/dev/null; then
      return 0
    fi
    sleep 1
  done
  return 1
}

latest_url() {
  docker logs wolf 2>&1 \
    | grep -oE 'http://[^[:space:]]+:47989/pin/#[^[:space:]]+' \
    | tail -n 1 || true
}

print_url() {
  local url=$1 local_url
  local_url=$(printf '%s' "$url" | sed -E 's#^http://[^/]+#http://127.0.0.1:47989#')
  echo
  echo "Open this pairing page in Chrome on the gaming PC and enter the PIN shown by Moonlight:"
  echo "  $local_url"
  echo "From a phone on LAN/Tailscale, replace 127.0.0.1 with the gaming PC address:"
  echo "  $url"
  echo
  echo "Do NOT use port 47984 in a browser; it is the paired-client HTTPS port."
}

if [ "$MODE" = stop ]; then
  echo "==> stopping Wolf"
  compose down
  exit 0
fi

if [ "$MODE" = url ]; then
  if ! running; then
    echo "Wolf is not running; start it with: sudo $0 --start-only" >&2
    exit 1
  fi
  url=$(latest_url)
  if [ -z "$url" ]; then
    echo "No pairing URL found yet. Trigger pairing in Moonlight and run this again." >&2
    exit 1
  fi
  print_url "$url"
  exit 0
fi

if ! running; then
  echo "==> starting Wolf in desktop mode (desktop stays running)"
  compose up -d
else
  echo "==> Wolf is already running"
fi

if ! wait_http_port; then
  echo "Wolf did not open HTTP port 47989; recent logs:" >&2
  docker logs --tail 80 wolf 2>&1 >&2 || true
  exit 1
fi
echo "Wolf is ready (HTTP 47989, HTTPS 47984)."
echo "Keep the desktop active while pairing."

if [ "$MODE" = start ]; then
  echo "Next: open Moonlight, add the gaming PC and start pairing, then run:"
  echo "  sudo $0 --url"
  exit 0
fi

echo
echo "Waiting for Moonlight to start pairing (timeout ${TIMEOUT}s)..."
echo "In Moonlight: add the gaming PC, select it and choose Pair."
echo "Press Ctrl-C to stop watching; Wolf stays running."
url=""
for _ in $(seq 1 "$TIMEOUT"); do
  url=$(latest_url)
  if [ -n "$url" ]; then
    break
  fi
  sleep 1
done

if [ -z "$url" ]; then
  echo "No pairing URL appeared within ${TIMEOUT}s." >&2
  echo "Make sure Moonlight is pointed at this host and try again." >&2
  exit 1
fi
print_url "$url"
