#!/usr/bin/env bash
# Install or update the Kytkin Node on the managed machine.
# The script validates everything first and rolls back on any failure.
set -Eeuo pipefail

SCRIPT_PATH="${BASH_SOURCE[0]:-}"
ROOT=""
if [ -n "$SCRIPT_PATH" ] && [ -f "$SCRIPT_PATH" ]; then
  candidate=$(cd "$(dirname "$SCRIPT_PATH")/.." && pwd)
  if [ -f "$candidate/services/stream/compose.yaml" ] && [ -d "$candidate/deploy/systemd" ]; then
    ROOT=$candidate
  fi
fi

BINARY=""
HUB_URL=""
TOKEN=""
VERSION="${KYTKIN_VERSION:-}"
NO_START=0
FORCE_RELEASE=0
RELEASE_TMP=""
RELEASE_LATEST_BASE="${KYTKIN_RELEASE_LATEST_BASE:-https://github.com/jonnevuorela/kytkin/releases/latest/download}"

ENV_FILE=/etc/kytkin/node.env
UNIT_FILE=/etc/systemd/system/kytkin-node.service
BIN_TARGET=/usr/local/bin/kytkin-node
CATALOG_TARGET=/usr/local/share/kytkin/catalog
SERVICES_DIR=/etc/kytkin/services
STATE_DIR=/var/lib/kytkin
SHARE_DIR=/usr/local/share/kytkin

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-node.sh [options]

Options:
  --binary PATH      kytkin-node binary (local checkout mode)
  --version TAG      install a specific GitHub release, e.g. v0.2.0
  --hub-url URL      Kytkin Hub URL, e.g. http://<HUB-ADDRESS>:8788
  --token TOKEN      access token from the Hub
  --no-start         install and validate, but do not enable/start the service
  -h, --help         show this help

When run with curl (or outside a Kytkin checkout), the installer downloads the
latest GitHub release assets and verifies SHA256SUMS. Copy the ready command
printed by install-hub.sh. Any value containing a <...> placeholder is rejected
instead of being installed.

If --hub-url or --token is omitted, the script reuses valid values from
/etc/kytkin/node.env or prompts for them on a terminal. A failed install
restores the previous files and removes anything it created.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --binary) [ "$#" -ge 2 ] || { echo "--binary needs a path" >&2; exit 2; }; BINARY=$2; shift 2 ;;
    --version) [ "$#" -ge 2 ] || { echo "--version needs a tag" >&2; exit 2; }; VERSION=$2; FORCE_RELEASE=1; shift 2 ;;
    --hub-url) [ "$#" -ge 2 ] || { echo "--hub-url needs a value" >&2; exit 2; }; HUB_URL=$2; shift 2 ;;
    --token) [ "$#" -ge 2 ] || { echo "--token needs a value" >&2; exit 2; }; TOKEN=$2; shift 2 ;;
    --no-start) NO_START=1; shift ;;
    --no-restart) NO_START=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

fail() { echo "error: $*" >&2; exit 1; }
early_cleanup() {
  if [ -n "${RELEASE_TMP:-}" ]; then
    rm -rf "$RELEASE_TMP"
  fi
}

[ "$(id -u)" -eq 0 ] || fail "run as root: sudo $0 $*"
[ -d /run/systemd/system ] || fail "systemd is required"
for cmd in install cp mv rm mkdir chmod systemctl id mktemp cat sleep grep dirname basename docker tr; do
  command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done
docker info >/dev/null 2>&1 || fail "Docker daemon is not reachable (is docker.service running?)"
docker compose version >/dev/null 2>&1 || fail "Docker Compose v2 plugin is missing (docker compose version)"

RELEASE_MODE=0
if [ "$FORCE_RELEASE" -eq 1 ] || [ -z "$ROOT" ]; then
  RELEASE_MODE=1
fi

release_base_for() {
  local version=$1 tag
  if [ -n "$version" ]; then
    tag=$version
    case "$tag" in v*) ;; *) tag="v$tag" ;; esac
    if [ -n "${KYTKIN_RELEASE_BASE:-}" ]; then
      printf '%s' "$KYTKIN_RELEASE_BASE"
    else
      printf 'https://github.com/jonnevuorela/kytkin/releases/download/%s' "$tag"
    fi
  else
    printf '%s' "$RELEASE_LATEST_BASE"
  fi
}

download_file() {
  local url=$1 dest=$2 fetch nonce="$RANDOM$RANDOM"
  case "$url" in
    *\?*) fetch="${url}&kytkin_cb=${nonce}" ;;
    *) fetch="${url}?kytkin_cb=${nonce}" ;;
  esac
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 2 -o "$dest" "$fetch" || fail "download failed: $url"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$fetch" || fail "download failed: $url"
  else
    fail "curl or wget is required to download release assets"
  fi
}

if [ "$RELEASE_MODE" -eq 1 ]; then
  command -v curl >/dev/null 2>&1 || command -v wget >/dev/null 2>&1 || fail "curl or wget is required for release installation"
  for cmd in tar sha256sum uname; do
    command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
  done
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) fail "unsupported architecture: $(uname -m)" ;;
  esac
  RELEASE_BASE=$(release_base_for "$VERSION")
  RELEASE_TMP=$(mktemp -d "${TMPDIR:-/tmp}/kytkin-node-release.XXXXXX")
  trap early_cleanup EXIT
  download_file "$RELEASE_BASE/SHA256SUMS" "$RELEASE_TMP/SHA256SUMS"
  for asset in "kytkin-node-linux-$arch" "kytkin-catalog.tar.gz" "kytkin-node.service"; do
    grep -q "  $asset\$" "$RELEASE_TMP/SHA256SUMS" || fail "release SHA256SUMS has no entry for $asset"
    download_file "$RELEASE_BASE/$asset" "$RELEASE_TMP/$asset"
  done
  grep -E "  (kytkin-node-linux-$arch|kytkin-catalog.tar.gz|kytkin-node.service)\$" "$RELEASE_TMP/SHA256SUMS" > "$RELEASE_TMP/selected.sha"
  (cd "$RELEASE_TMP" && sha256sum -c selected.sha >/dev/null) || fail "release checksum verification failed"
  mkdir -p "$RELEASE_TMP/catalog"
  tar -xzf "$RELEASE_TMP/kytkin-catalog.tar.gz" -C "$RELEASE_TMP/catalog"
  BINARY="$RELEASE_TMP/kytkin-node-linux-$arch"
  CATALOG_SRC="$RELEASE_TMP/catalog"
  UNIT_SRC="$RELEASE_TMP/kytkin-node.service"
else
  if [ -z "$BINARY" ]; then
    BINARY="$ROOT/bin/kytkin-node"
  fi
  CATALOG_SRC="$ROOT/services"
  UNIT_SRC="$ROOT/deploy/systemd/kytkin-node.service"
fi

[ -f "$BINARY" ] || fail "binary not found: $BINARY"
BINARY=$(cd "$(dirname "$BINARY")" && pwd)/$(basename "$BINARY")
if [ "$RELEASE_MODE" -eq 1 ]; then
  chmod 0755 "$BINARY"
fi
[ -x "$BINARY" ] || fail "binary is not executable: $BINARY"
"$BINARY" --version >/dev/null 2>&1 || fail "binary cannot run: $BINARY"

[ -f "$UNIT_SRC" ] || fail "systemd unit not found: $UNIT_SRC"
CATALOG_SRC=$(cd "$CATALOG_SRC" && pwd)
[ -d "$CATALOG_SRC" ] || fail "service catalog directory not found: $CATALOG_SRC"
catalog_count=0
for dir in "$CATALOG_SRC"/*/; do
  if [ -f "$dir/compose.yaml" ]; then
    catalog_count=$((catalog_count + 1))
  fi
done
[ "$catalog_count" -gt 0 ] || fail "service catalog has no packages: $CATALOG_SRC"

is_placeholder_token() {
  case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')" in
    ""|*"<"*|*">"*|*replace-with*|*change-me*|*changeme*|*example-token*|*your-token*|*dev-token*|*placeholder*|*hub-address*|*hub-url*) return 0 ;;
    *) return 1 ;;
  esac
}
is_placeholder_url() {
  case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')" in
    *"<"*|*">"*|*example.lan*|*replace-with*|*placeholder*|*hub-address*|*hub-url*) return 0 ;;
    *) return 1 ;;
  esac
}
read_env_value() {
  local file=$1 key=$2 line value=""
  if [ -f "$file" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      case "$line" in
        "$key="*) value=${line#*=}; value=${value%\"}; value=${value#\"}; value=${value%\'}; value=${value#\'} ;;
      esac
    done < "$file"
  fi
  printf '%s' "$value"
}
set_env_value() {
  local file=$1 key=$2 val=$3 tmp done=0 line
  tmp=$(mktemp "${file}.XXXXXX")
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      "$key="*) printf '%s=%s\n' "$key" "$val"; done=1 ;;
      *) printf '%s\n' "$line" ;;
    esac
  done < "$file" > "$tmp"
  if [ "$done" -eq 0 ]; then
    printf '%s=%s\n' "$key" "$val" >> "$tmp"
  fi
  chmod 0600 "$tmp"
  mv -f "$tmp" "$file"
}

existing_url=""
existing_token=""
if [ -f "$ENV_FILE" ]; then
  existing_url=$(read_env_value "$ENV_FILE" KYTKIN_HUB_URL)
  existing_token=$(read_env_value "$ENV_FILE" KYTKIN_TOKEN)
fi
URL_SOURCE=existing
TOKEN_SOURCE=existing
if [ -n "$HUB_URL" ]; then URL_SOURCE=argument; else HUB_URL=$existing_url; fi
if [ -n "$TOKEN" ]; then TOKEN_SOURCE=argument; else TOKEN=$existing_token; fi

if [ -t 0 ]; then
  if [ -z "$HUB_URL" ] || is_placeholder_url "$HUB_URL"; then
    read -r -p "Kytkin Hub URL (for example http://<HUB-ADDRESS>:8788): " answer || true
    HUB_URL=$answer
    URL_SOURCE=prompt
  fi
  if [ -z "$TOKEN" ] || is_placeholder_token "$TOKEN"; then
    read -r -s -p "Kytkin access token: " answer || true
    echo
    TOKEN=$answer
    TOKEN_SOURCE=prompt
  fi
fi
HUB_URL=${HUB_URL%/}
if [ -z "$HUB_URL" ]; then
  if [ -f /etc/kytkin/hub.env ] && [ ! -f "$ENV_FILE" ]; then
    fail "no Node configuration found on this machine. /etc/kytkin/hub.env is a Kytkin Hub configuration. Run install-node.sh on the managed Node machine with --hub-url and --token. To update the Hub here, run install-hub.sh."
  fi
  fail "KYTKIN_HUB_URL is missing. Pass --hub-url http://<HUB-ADDRESS>:8788 or edit /etc/kytkin/node.env with sudoedit"
fi
if is_placeholder_url "$HUB_URL"; then
  fail "KYTKIN_HUB_URL contains a <...> placeholder or example value. Copy the ready command printed at the end of install-hub.sh"
fi
printf '%s' "$HUB_URL" | grep -Eq '^https?://[^[:space:]]+$' || fail "KYTKIN_HUB_URL must be an http:// or https:// URL (use --hub-url or edit /etc/kytkin/node.env with sudoedit)"
if is_placeholder_token "$TOKEN"; then
  fail "KYTKIN_TOKEN is missing or contains a <...> placeholder. Copy the ready command printed at the end of install-hub.sh"
fi
[ "${#TOKEN}" -ge 16 ] || fail "KYTKIN_TOKEN is too short"

MAC=""
IFACE=""
detect_mac() {
  local iface dest rest mac path
  if [ -r /proc/net/route ]; then
    while IFS= read -r iface dest rest || [ -n "${iface:-}" ]; do
      [ "${iface:-}" = "Iface" ] && continue
      if [ "${dest:-}" = "00000000" ] && [ -n "${iface:-}" ] && [ "$iface" != "lo" ]; then
        path="/sys/class/net/$iface/address"
        if [ -r "$path" ]; then
          mac=$(tr 'A-F' 'a-f' < "$path" | tr -d '[:space:]')
          if printf '%s' "$mac" | grep -Eq '^([0-9a-f]{2}:){5}[0-9a-f]{2}$' && [ "$mac" != "00:00:00:00:00:00" ]; then
            IFACE=$iface
            MAC=$mac
            return 0
          fi
        fi
      fi
    done < /proc/net/route
  fi
  for path in /sys/class/net/*/address; do
    [ -r "$path" ] || continue
    iface=${path#/sys/class/net/}
    iface=${iface%/address}
    [ "$iface" = "lo" ] && continue
    mac=$(tr 'A-F' 'a-f' < "$path" | tr -d '[:space:]')
    if printf '%s' "$mac" | grep -Eq '^([0-9a-f]{2}:){5}[0-9a-f]{2}$' && [ "$mac" != "00:00:00:00:00:00" ]; then
      IFACE=$iface
      MAC=$mac
      return 0
    fi
  done
  return 1
}
detect_mac || true

BACKUP=$(mktemp -d "${TMPDIR:-/tmp}/kytkin-node-install.XXXXXX")
SUCCESS=0
WAS_ENABLED=0
WAS_ACTIVE=0
SHARE_CREATED=0
ETC_CREATED=0

backup_path() {
  local path=$1 dest="$BACKUP/files$1"
  if [ -e "$path" ] || [ -L "$path" ]; then
    mkdir -p "$(dirname "$dest")"
    cp -a "$path" "$dest"
  fi
}
restore_path() {
  local path=$1 backup="$BACKUP/files$1"
  rm -rf "$path"
  if [ -e "$backup" ] || [ -L "$backup" ]; then
    mkdir -p "$(dirname "$path")"
    cp -a "$backup" "$path"
  fi
}
rollback() {
  set +e
  echo "Rolling back Kytkin Node install..." >&2
  systemctl stop kytkin-node >/dev/null 2>&1
  restore_path "$BIN_TARGET"
  restore_path "$CATALOG_TARGET"
  restore_path "$UNIT_FILE"
  restore_path "$ENV_FILE"
  restore_path "$SERVICES_DIR"
  restore_path "$STATE_DIR"
  systemctl daemon-reload >/dev/null 2>&1
  systemctl reset-failed kytkin-node >/dev/null 2>&1
  if [ "$WAS_ENABLED" -eq 1 ]; then
    systemctl enable kytkin-node >/dev/null 2>&1
  else
    systemctl disable kytkin-node >/dev/null 2>&1
  fi
  if [ "$WAS_ACTIVE" -eq 1 ]; then
    systemctl start kytkin-node >/dev/null 2>&1
  fi
  [ "$SHARE_CREATED" -eq 1 ] && rmdir "$SHARE_DIR" 2>/dev/null
  [ "$ETC_CREATED" -eq 1 ] && rmdir /etc/kytkin 2>/dev/null
  rm -f "$(dirname "$BIN_TARGET")/.kytkin-node.new."* 2>/dev/null
  rm -f "${ENV_FILE}".* 2>/dev/null
  set -e
}
cleanup() {
  local rc=$?
  if [ "$SUCCESS" -ne 1 ]; then
    rollback
  fi
  rm -rf "$BACKUP"
  if [ -n "${RELEASE_TMP:-}" ]; then
    rm -rf "$RELEASE_TMP"
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

systemctl is-enabled --quiet kytkin-node 2>/dev/null && WAS_ENABLED=1 || true
systemctl is-active --quiet kytkin-node 2>/dev/null && WAS_ACTIVE=1 || true

for path in "$BIN_TARGET" "$CATALOG_TARGET" "$UNIT_FILE" "$ENV_FILE" "$SERVICES_DIR" "$STATE_DIR"; do
  backup_path "$path"
done
[ -e "$SHARE_DIR" ] || SHARE_CREATED=1
[ -e /etc/kytkin ] || ETC_CREATED=1

install -d -m 0755 "$(dirname "$BIN_TARGET")"
tmp_bin="$(dirname "$BIN_TARGET")/.kytkin-node.new.$$"
cp "$BINARY" "$tmp_bin"
chmod 0755 "$tmp_bin"
mv -f "$tmp_bin" "$BIN_TARGET"

rm -rf "$CATALOG_TARGET"
install -d -m 0755 "$CATALOG_TARGET"
for dir in "$CATALOG_SRC"/*/; do
  [ -f "$dir/compose.yaml" ] || continue
  cp -a "$dir" "$CATALOG_TARGET/$(basename "$dir")"
done
chmod -R a+rX "$CATALOG_TARGET"

install -m 0644 "$UNIT_SRC" "$UNIT_FILE"
install -d -m 0750 /etc/kytkin
install -d -m 0755 "$SERVICES_DIR" "$STATE_DIR"

if [ ! -f "$ENV_FILE" ]; then
  cat > "$ENV_FILE" <<EOF
# Generated by Kytkin scripts/install-node.sh.
KYTKIN_HUB_URL=$HUB_URL
KYTKIN_TOKEN=$TOKEN
KYTKIN_SERVICES_DIR=$SERVICES_DIR
KYTKIN_CATALOG_DIR=$CATALOG_TARGET
KYTKIN_STATE_DIR=$STATE_DIR
KYTKIN_POLL_INTERVAL=1s
KYTKIN_RECONCILE_INTERVAL=3s
# Power commands are auto-detected (Omarchy or systemd). Override if needed:
# KYTKIN_SUSPEND_CMD=systemctl suspend
# KYTKIN_REBOOT_CMD=systemctl reboot
# KYTKIN_POWEROFF_CMD=systemctl poweroff
EOF
  chmod 0600 "$ENV_FILE"
else
  if [ "$URL_SOURCE" != existing ] || [ -z "$existing_url" ] || is_placeholder_url "$existing_url"; then
    set_env_value "$ENV_FILE" KYTKIN_HUB_URL "$HUB_URL"
  fi
  if [ "$TOKEN_SOURCE" != existing ] || [ -z "$existing_token" ] || is_placeholder_token "$existing_token"; then
    set_env_value "$ENV_FILE" KYTKIN_TOKEN "$TOKEN"
  fi
  set_env_value "$ENV_FILE" KYTKIN_SERVICES_DIR "$SERVICES_DIR"
  set_env_value "$ENV_FILE" KYTKIN_CATALOG_DIR "$CATALOG_TARGET"
  set_env_value "$ENV_FILE" KYTKIN_STATE_DIR "$STATE_DIR"
  chmod 0600 "$ENV_FILE"
fi

"$BIN_TARGET" --env-file "$ENV_FILE" --check-config >/dev/null || fail "Node configuration validation failed"

systemctl daemon-reload
if [ "$NO_START" -eq 0 ]; then
  systemctl enable kytkin-node >/dev/null
  systemctl restart kytkin-node
  sleep 1
  if ! systemctl is-active --quiet kytkin-node; then
    if command -v journalctl >/dev/null 2>&1; then
      journalctl -u kytkin-node -n 20 --no-pager >&2 || true
    fi
    fail "kytkin-node failed to start"
  fi
fi

SUCCESS=1
echo
echo "Kytkin Node installed."
echo "Hub URL: $HUB_URL"
if [ -n "$MAC" ]; then
  echo "Node interface: ${IFACE:-unknown}"
  echo "Node MAC: $MAC"
  echo
  echo "Give this MAC to the Hub by setting it in /etc/kytkin/hub.env on the Hub:"
  echo "  KYTKIN_NODE_MAC=$MAC"
  echo "(The Hub also learns the MAC automatically on the Node's first check-in.)"
else
  echo "Node MAC: could not detect. Set KYTKIN_NODE_MAC manually on the Hub."
fi
if [ "$NO_START" -eq 0 ]; then
  echo
  echo "Service: kytkin-node is enabled and running"
else
  echo
  echo "Service installed but not started (--no-start). Run: sudo systemctl enable --now kytkin-node"
fi
