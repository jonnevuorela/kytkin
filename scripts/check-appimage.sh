#!/usr/bin/env bash
# Smoke-test a Kytkin AppImage for SteamOS (Steam Deck) compatibility.
# Checks: AppImage extracts, x86-64 Electron binary runs as Node, no missing
# shared libraries on the host, and required GLIBC symbols fit SteamOS 2.43.
set -euo pipefail

IMG=${1:?usage: check-appimage.sh <AppImage>}
[ -f "$IMG" ] || { echo "missing $IMG" >&2; exit 1; }
IMG=$(cd "$(dirname "$IMG")" && pwd)/$(basename "$IMG")
chmod +x "$IMG"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
(cd "$TMP" && "$IMG" --appimage-extract >/dev/null)
ROOT="$TMP/squashfs-root"

[ -x "$ROOT/AppRun" ] || { echo "AppRun missing from AppImage" >&2; exit 1; }
[ -f "$ROOT/resources/app.asar" ] || { echo "resources/app.asar missing from AppImage" >&2; exit 1; }
# The packaged app must contain the Kytkin UI build.
grep -aq "Kytkin" "$ROOT/resources/app.asar" || { echo "Kytkin UI not found in app.asar" >&2; exit 1; }

BIN=$(find "$ROOT" -maxdepth 1 -type f -name 'kytkin' | head -n1)
[ -n "$BIN" ] || { echo "kytkin binary missing from AppImage" >&2; exit 1; }
file "$BIN" | grep -q 'ELF 64-bit LSB.*x86-64' || { echo "not an x86-64 ELF: $BIN" >&2; exit 1; }

if command -v ldd >/dev/null 2>&1; then
  MISSING=$(ldd "$BIN" 2>/dev/null | grep 'not found' || true)
  [ -z "$MISSING" ] || { echo "missing libraries on runner: $MISSING" >&2; exit 1; }
fi

# SteamOS on Steam Deck currently ships glibc 2.43. Refuse binaries needing newer symbols.
MAX_GLIBC="unknown"
if command -v objdump >/dev/null 2>&1; then
  MAX_GLIBC=$(objdump -T "$BIN" 2>/dev/null | grep -oE 'GLIBC_[0-9]+\.[0-9]+' | sort -V | tail -n1 | cut -d_ -f2)
  MAX_GLIBC=${MAX_GLIBC:-unknown}
  if [ "$MAX_GLIBC" != "unknown" ]; then
    python3 - "$MAX_GLIBC" 2.43 <<'PY'
import sys
ver = tuple(int(x) for x in sys.argv[1].split("."))
limit = tuple(int(x) for x in sys.argv[2].split("."))
if ver > limit:
    print(f"AppImage needs GLIBC {sys.argv[1]} > SteamOS limit {sys.argv[2]}", file=sys.stderr)
    sys.exit(1)
PY
  fi
fi

ELECTRON=$(ELECTRON_RUN_AS_NODE=1 "$BIN" -e 'console.log(process.versions.electron)')
[ -n "$ELECTRON" ] || { echo "Electron failed to start as Node" >&2; exit 1; }
echo "AppImage OK: Electron $ELECTRON, required GLIBC <= ${MAX_GLIBC} (SteamOS 2.43)"
