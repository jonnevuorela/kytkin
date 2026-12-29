#!/usr/bin/env bash
# Show the Moonlight pairing URL from the installed Stream service's Wolf logs.
# Pairing happens on the host's streaming ports; it never uses a web browser.
set -euo pipefail

DIR=${KYTKIN_STREAM_DIR:-/etc/kytkin/services/stream}
if [ ! -f "$DIR/compose.yaml" ]; then
  echo "Stream service is not installed at $DIR" >&2
  exit 1
fi

url=$(docker compose -p kytkin-stream --env-file "$DIR/.env" -f "$DIR/compose.yaml" logs wolf 2>&1 \
  | grep -Eo 'https?://[^ ]+:47989/pin/#[A-Za-z0-9_-]+' | tail -1 || true)
if [ -z "$url" ]; then
  echo "No pairing URL found. Start Stream first, wait for Wolf to boot, and try again." >&2
  echo "Logs: docker compose -p kytkin-stream --env-file $DIR/.env -f $DIR/compose.yaml logs wolf" >&2
  exit 1
fi
echo "$url"
