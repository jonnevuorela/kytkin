#!/usr/bin/env bash
# Build the Decky plugin and write a minimal Decky custom-store directory:
#   index.json        GET <store-url>
#   versions.json     GET <store-url>/versions
#   kytkin-decky.zip  artifact referenced by both files
#
# Usage: scripts/publish-decky-store.sh <version> <artifact-url> [outdir]
set -euo pipefail

VERSION=${1:?usage: publish-decky-store.sh <version> <artifact-url> [outdir]}
ARTIFACT_URL=${2:?usage: publish-decky-store.sh <version> <artifact-url> [outdir]}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=${3:-"$ROOT/dist/decky-store"}

mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)

if command -v pnpm >/dev/null 2>&1; then
  (cd "$ROOT" && pnpm --filter @kytkin/decky build >/dev/null)
else
  echo "warning: pnpm not found; packaging existing decky/dist" >&2
fi

"$ROOT/scripts/package-decky.sh" "$VERSION" "$OUT" >/dev/null
ZIP="$OUT/kytkin-decky-v${VERSION}.zip"
HASH=$(sha256sum "$ZIP" | awk '{print $1}')
CREATED=$(date -u +%Y-%m-%dT%H:%M:%SZ)

python3 - "$OUT" "$VERSION" "$HASH" "$ARTIFACT_URL" "$CREATED" <<'PY'
import json
import os
import sys

out, version, digest, artifact, created = sys.argv[1:]
plugins = [{
    "id": 9001,
    "name": "Kytkin",
    "author": "Kytkin contributors",
    "description": "Control plane for a Linux gaming machine and homelab server.",
    "tags": ["control", "remote"],
    "image_url": "",
    "versions": [{
        "name": version,
        "hash": digest,
        "created": created,
        "downloads": 0,
        "updates": 0,
        "artifact": artifact,
    }],
}]
with open(os.path.join(out, "index.json"), "w", encoding="utf-8") as fh:
    json.dump(plugins, fh, indent=2)
    fh.write("\n")
with open(os.path.join(out, "versions.json"), "w", encoding="utf-8") as fh:
    json.dump({"Kytkin": [version, digest, artifact]}, fh, indent=2)
    fh.write("\n")
PY

cp "$ZIP" "$OUT/kytkin-decky.zip"
echo "Published Kytkin $VERSION ($HASH) in $OUT"
