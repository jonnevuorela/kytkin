#!/usr/bin/env bash
# Build the Decky plugin ZIP in the layout expected by Decky Loader v4:
# one top-level folder containing plugin.json, main.py, package.json and dist/.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
VERSION=${1:?usage: package-decky.sh <version> [outdir]}
OUT=${2:-"$ROOT/dist"}
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

[ -f "$ROOT/decky/dist/index.js" ] || {
  echo "decky/dist/index.js is missing; run: pnpm --filter @kytkin/decky build" >&2
  exit 1
}
if [ "${KYTKIN_ALLOW_STALE_DECKY:-0}" != "1" ]; then
  for src in "$ROOT"/decky/src/*; do
    if [ "$src" -nt "$ROOT/decky/dist/index.js" ]; then
      echo "decky/dist is older than $src; run: pnpm --filter @kytkin/decky build" >&2
      exit 1
    fi
  done
fi

mkdir -p "$STAGE/kytkin" "$OUT"
OUT=$(cd "$OUT" && pwd)
cp "$ROOT/decky/plugin.json" "$ROOT/decky/main.py" "$ROOT/decky/package.json" "$STAGE/kytkin/"
python3 - "$STAGE/kytkin/package.json" "$VERSION" <<'PATCH'
import json, sys
path, version = sys.argv[1], sys.argv[2]
with open(path, encoding="utf-8") as fh:
    data = json.load(fh)
data["version"] = version
with open(path, "w", encoding="utf-8") as fh:
    json.dump(data, fh, indent=2)
    fh.write("\n")
PATCH
cp -R "$ROOT/decky/dist" "$STAGE/kytkin/dist"

ZIP="$OUT/kytkin-decky-v${VERSION}.zip"
rm -f "$ZIP"
(cd "$STAGE" && zip -qr -X "$ZIP" kytkin)
echo "$ZIP"
