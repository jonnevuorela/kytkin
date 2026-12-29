#!/usr/bin/env bash
# Build all GitHub release assets for one Kytkin version.
set -Eeuo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
VERSION=${1:?usage: build-release.sh <version> [outdir]}
VERSION=${VERSION#v}
OUT=${2:-"$ROOT/out"}

fail() { echo "error: $*" >&2; exit 1; }

for cmd in go node pnpm tar sha256sum python3; do
  command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done

cd "$ROOT"
export ELECTRON_SKIP_BINARY_DOWNLOAD=${ELECTRON_SKIP_BINARY_DOWNLOAD:-1}
pnpm install --frozen-lockfile
pnpm --filter @kytkin/web build
pnpm --filter @kytkin/decky build

mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
rm -f "$OUT"/kytkin-hub-linux-* "$OUT"/kytkin-node-linux-* "$OUT"/kytkin-web.tar.gz \
  "$OUT"/kytkin-catalog.tar.gz "$OUT"/kytkin-deploy.tar.gz "$OUT"/kytkin-hub.service \
  "$OUT"/kytkin-node.service "$OUT"/kytkin-decky-v*.zip "$OUT"/install-hub.sh \
  "$OUT"/install-node.sh "$OUT"/uninstall-hub.sh "$OUT"/uninstall-node.sh \
  "$OUT"/wolf-pair.sh "$OUT"/SHA256SUMS "$OUT"/Kytkin-*-x86_64.AppImage

for arch in amd64 arm64; do
  (cd "$ROOT/hub" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "$OUT/kytkin-hub-linux-$arch" .)
  (cd "$ROOT/node" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "$OUT/kytkin-node-linux-$arch" .)
done

tar -czf "$OUT/kytkin-web.tar.gz" -C "$ROOT/client/web/dist" .
tar --exclude='__pycache__' --exclude='*.pyc' -czf "$OUT/kytkin-catalog.tar.gz" -C "$ROOT/services" .
tar -czf "$OUT/kytkin-deploy.tar.gz" -C "$ROOT" deploy scripts docs .env.example README.md LICENSE
cp "$ROOT/deploy/systemd/kytkin-hub.service" "$ROOT/deploy/systemd/kytkin-node.service" "$OUT/"
cp "$ROOT/scripts/install-hub.sh" "$ROOT/scripts/install-node.sh" \
  "$ROOT/scripts/uninstall-hub.sh" "$ROOT/scripts/uninstall-node.sh" \
  "$ROOT/scripts/wolf-pair.sh" "$OUT/"

bash "$ROOT/scripts/package-decky.sh" "$VERSION" "$OUT" >/dev/null
python3 "$ROOT/scripts/check-decky-zip.py" "$OUT/kytkin-decky-v$VERSION.zip"

if [ "${BUILD_APPIMAGE:-0}" = "1" ]; then
  cp "$ROOT/client/desktop/package.json" "$ROOT/client/desktop/package.json.bak"
  trap 'mv -f "$ROOT/client/desktop/package.json.bak" "$ROOT/client/desktop/package.json"' EXIT
  node -e '
    const fs = require("fs");
    const p = process.argv[1];
    const d = JSON.parse(fs.readFileSync(p, "utf8"));
    d.version = process.argv[2];
    fs.writeFileSync(p, JSON.stringify(d, null, 2) + "\n");
  ' "$ROOT/client/desktop/package.json" "$VERSION"
  (cd "$ROOT" && pnpm --filter @kytkin/desktop build)
  cp "$ROOT/client/desktop/release/Kytkin-${VERSION}-x86_64.AppImage" "$OUT/"
  mv -f "$ROOT/client/desktop/package.json.bak" "$ROOT/client/desktop/package.json"
  trap - EXIT
fi

(
  cd "$OUT"
  files=(
    kytkin-hub-linux-amd64 kytkin-hub-linux-arm64
    kytkin-node-linux-amd64 kytkin-node-linux-arm64
    kytkin-web.tar.gz kytkin-catalog.tar.gz kytkin-deploy.tar.gz
    kytkin-hub.service kytkin-node.service
    "kytkin-decky-v${VERSION}.zip"
    install-hub.sh install-node.sh uninstall-hub.sh uninstall-node.sh wolf-pair.sh
  )
  if [ -f "Kytkin-${VERSION}-x86_64.AppImage" ]; then
    files+=("Kytkin-${VERSION}-x86_64.AppImage")
  fi
  sha256sum "${files[@]}" > SHA256SUMS
)

echo "Built Kytkin v${VERSION} assets in $OUT"
