#!/usr/bin/env bash
# Build the Decky plugin ZIP in the layout expected by Decky Loader v4:
# one top-level folder containing plugin.json, main.py, package.json and dist/.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
VERSION=${1:?usage: package-decky.sh <version> [outdir]}
OUT=${2:-"$ROOT/dist"}
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

mkdir -p "$STAGE/kytkin" "$OUT"
OUT=$(cd "$OUT" && pwd)
cp "$ROOT/decky/plugin.json" "$ROOT/decky/main.py" "$ROOT/decky/package.json" "$STAGE/kytkin/"
cp -R "$ROOT/decky/dist" "$STAGE/kytkin/dist"

ZIP="$OUT/kytkin-decky-v${VERSION}.zip"
rm -f "$ZIP"
(cd "$STAGE" && zip -qr -X "$ZIP" kytkin)
echo "$ZIP"
