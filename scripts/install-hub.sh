#!/usr/bin/env bash
# Install or update the Kytkin Hub, web panel and service catalog.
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
WEB_DIR=""
LISTEN_ADDR=""
TOKEN=""
VERSION="${KYTKIN_VERSION:-}"
NO_START=0
FORCE_RELEASE=0
RELEASE_TMP=""
RELEASE_LATEST_BASE="${KYTKIN_RELEASE_LATEST_BASE:-https://github.com/jonnevuorela/kytkin/releases/latest/download}"

ENV_FILE=/etc/kytkin/hub.env
UNIT_FILE=/etc/systemd/system/kytkin-hub.service
BIN_TARGET=/usr/local/bin/kytkin-hub
WEB_TARGET=/usr/local/share/kytkin/web
CATALOG_TARGET=/usr/local/share/kytkin/catalog
STATE_DIR=/var/lib/kytkin
SHARE_DIR=/usr/local/share/kytkin

usage() {
  cat <<'EOF'
Usage: sudo scripts/install-hub.sh [options]

Options:
  --binary PATH        kytkin-hub binary (local checkout mode)
  --web-dir DIR        built web panel (local checkout mode)
  --version TAG        install a specific GitHub release, e.g. v0.2.0
  --listen-addr ADDR   Hub listen address (default: 127.0.0.1:8788)
  --token TOKEN        use an existing access token (default: reuse or generate)
  --no-start           install and validate, but do not enable/start the service
  -h, --help           show this help

When run with curl (or outside a Kytkin checkout), the installer downloads the
latest GitHub release assets and verifies SHA256SUMS. The installer is
transactional: a failed install restores the previous files and removes
anything it created. A generated token and a ready Node install command are
printed at the end.
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --binary) [ "$#" -ge 2 ] || { echo "--binary needs a path" >&2; exit 2; }; BINARY=$2; shift 2 ;;
    --web-dir) [ "$#" -ge 2 ] || { echo "--web-dir needs a path" >&2; exit 2; }; WEB_DIR=$2; shift 2 ;;
    --version) [ "$#" -ge 2 ] || { echo "--version needs a tag" >&2; exit 2; }; VERSION=$2; FORCE_RELEASE=1; shift 2 ;;
    --listen-addr) [ "$#" -ge 2 ] || { echo "--listen-addr needs a value" >&2; exit 2; }; LISTEN_ADDR=$2; shift 2 ;;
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
for cmd in install cp mv rm mkdir chmod chown systemctl useradd groupadd getent id od tr mktemp cat sleep grep dirname basename ss; do
  command -v "$cmd" >/dev/null 2>&1 || fail "required command not found: $cmd"
done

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
  RELEASE_TMP=$(mktemp -d "${TMPDIR:-/tmp}/kytkin-hub-release.XXXXXX")
  trap early_cleanup EXIT
  download_file "$RELEASE_BASE/SHA256SUMS" "$RELEASE_TMP/SHA256SUMS"
  for asset in "kytkin-hub-linux-$arch" "kytkin-web.tar.gz" "kytkin-catalog.tar.gz" "kytkin-hub.service"; do
    grep -q "  $asset\$" "$RELEASE_TMP/SHA256SUMS" || fail "release SHA256SUMS has no entry for $asset"
    download_file "$RELEASE_BASE/$asset" "$RELEASE_TMP/$asset"
  done
  grep -E "  (kytkin-hub-linux-$arch|kytkin-web.tar.gz|kytkin-catalog.tar.gz|kytkin-hub.service)\$" "$RELEASE_TMP/SHA256SUMS" > "$RELEASE_TMP/selected.sha"
  (cd "$RELEASE_TMP" && sha256sum -c selected.sha >/dev/null) || fail "release checksum verification failed"
  mkdir -p "$RELEASE_TMP/web" "$RELEASE_TMP/catalog"
  tar -xzf "$RELEASE_TMP/kytkin-web.tar.gz" -C "$RELEASE_TMP/web"
  tar -xzf "$RELEASE_TMP/kytkin-catalog.tar.gz" -C "$RELEASE_TMP/catalog"
  BINARY="$RELEASE_TMP/kytkin-hub-linux-$arch"
  WEB_DIR="$RELEASE_TMP/web"
  CATALOG_SRC="$RELEASE_TMP/catalog"
  UNIT_SRC="$RELEASE_TMP/kytkin-hub.service"
else
  if [ -z "$BINARY" ]; then
    BINARY="$ROOT/bin/kytkin-hub"
  fi
  if [ -z "$WEB_DIR" ]; then
    WEB_DIR="$ROOT/client/web/dist"
  fi
  CATALOG_SRC="$ROOT/services"
  UNIT_SRC="$ROOT/deploy/systemd/kytkin-hub.service"
fi

[ -f "$BINARY" ] || fail "binary not found: $BINARY"
BINARY=$(cd "$(dirname "$BINARY")" && pwd)/$(basename "$BINARY")
if [ "$RELEASE_MODE" -eq 1 ]; then
  chmod 0755 "$BINARY"
fi
[ -x "$BINARY" ] || fail "binary is not executable: $BINARY"
"$BINARY" --version >/dev/null 2>&1 || fail "binary cannot run: $BINARY"

[ -f "$WEB_DIR/index.html" ] || fail "web panel not found at $WEB_DIR (run 'make build-web' with pnpm installed, or pass --web-dir)"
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
gen_token() {
  local value
  value=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  [ "${#value}" -eq 64 ] || fail "could not generate a random token"
  printf '%s' "$value"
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
  chmod 0640 "$tmp"
  chown root:kytkin "$tmp" 2>/dev/null || true
  mv -f "$tmp" "$file"
}

existing_listen=""
existing_token=""
if [ -f "$ENV_FILE" ]; then
  existing_listen=$(read_env_value "$ENV_FILE" KYTKIN_LISTEN_ADDR)
  existing_token=$(read_env_value "$ENV_FILE" KYTKIN_TOKEN)
fi
if [ -z "$LISTEN_ADDR" ]; then
  if [ -n "$existing_listen" ] && [ "$existing_listen" != "replace-with-a-long-random-token" ]; then
    LISTEN_ADDR=$existing_listen
  else
    LISTEN_ADDR=127.0.0.1:8788
  fi
fi
if is_placeholder_url "$LISTEN_ADDR"; then
  fail "listen address contains a placeholder ($LISTEN_ADDR). Use a real address:port such as 127.0.0.1:8788 or \$(tailscale ip -4):8788"
fi
printf '%s' "$LISTEN_ADDR" | grep -Eq '^[^:[:space:]]+:[0-9]+$' || fail "listen address must be host:port, got: $LISTEN_ADDR"

TOKEN_SOURCE=existing
if [ -n "$TOKEN" ]; then
  is_placeholder_token "$TOKEN" && fail "--token is a placeholder. Use the generated token or copy the full command from the Hub output"
  [ "${#TOKEN}" -ge 16 ] || fail "--token must be at least 16 characters"
  TOKEN_SOURCE=argument
elif [ -n "$existing_token" ] && ! is_placeholder_token "$existing_token"; then
  TOKEN=$existing_token
else
  TOKEN=$(gen_token)
  TOKEN_SOURCE=generated
fi

PORT=${LISTEN_ADDR##*:}
listeners=$(ss -H -ltnp 2>/dev/null | grep -E "[:.]${PORT}[[:space:]]" || true)
if [ -n "$listeners" ]; then
  other_listeners=$(printf '%s\n' "$listeners" | grep -v 'kytkin-hub' || true)
  if [ -n "$other_listeners" ]; then
    echo "error: port $PORT is already in use:" >&2
    printf '%s\n' "$other_listeners" >&2
    fail "choose another --listen-addr port or free the listener above"
  fi
fi

BACKUP=$(mktemp -d "${TMPDIR:-/tmp}/kytkin-hub-install.XXXXXX")
SUCCESS=0
WAS_ENABLED=0
WAS_ACTIVE=0
GROUP_CREATED=0
USER_CREATED=0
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
  echo "Rolling back Kytkin Hub install..." >&2
  systemctl stop kytkin-hub >/dev/null 2>&1
  restore_path "$BIN_TARGET"
  restore_path "$WEB_TARGET"
  restore_path "$CATALOG_TARGET"
  restore_path "$UNIT_FILE"
  restore_path "$ENV_FILE"
  restore_path "$STATE_DIR"
  systemctl daemon-reload >/dev/null 2>&1
  systemctl reset-failed kytkin-hub >/dev/null 2>&1
  if [ "$WAS_ENABLED" -eq 1 ]; then
    systemctl enable kytkin-hub >/dev/null 2>&1
  else
    systemctl disable kytkin-hub >/dev/null 2>&1
  fi
  if [ "$WAS_ACTIVE" -eq 1 ]; then
    systemctl start kytkin-hub >/dev/null 2>&1
  fi
  if [ "$USER_CREATED" -eq 1 ]; then userdel kytkin >/dev/null 2>&1; fi
  if [ "$GROUP_CREATED" -eq 1 ]; then groupdel kytkin >/dev/null 2>&1; fi
  [ "$SHARE_CREATED" -eq 1 ] && rmdir "$SHARE_DIR" 2>/dev/null
  [ "$ETC_CREATED" -eq 1 ] && rmdir /etc/kytkin 2>/dev/null
  rm -f "$(dirname "$BIN_TARGET")/.kytkin-hub.new."* 2>/dev/null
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

systemctl is-enabled --quiet kytkin-hub 2>/dev/null && WAS_ENABLED=1 || true
systemctl is-active --quiet kytkin-hub 2>/dev/null && WAS_ACTIVE=1 || true

for path in "$BIN_TARGET" "$WEB_TARGET" "$CATALOG_TARGET" "$UNIT_FILE" "$ENV_FILE" "$STATE_DIR"; do
  backup_path "$path"
done
[ -e "$SHARE_DIR" ] || SHARE_CREATED=1
[ -e /etc/kytkin ] || ETC_CREATED=1

if ! getent group kytkin >/dev/null; then
  groupadd --system kytkin
  GROUP_CREATED=1
fi
if ! id -u kytkin >/dev/null 2>&1; then
  useradd --system --gid kytkin --home-dir "$STATE_DIR" --shell /usr/sbin/nologin --create-home kytkin
  USER_CREATED=1
fi
install -d -m 0750 -o kytkin -g kytkin "$STATE_DIR"
install -d -m 0750 /etc/kytkin
install -d -m 0755 "$SHARE_DIR"

install -d -m 0755 "$(dirname "$BIN_TARGET")"
tmp_bin="$(dirname "$BIN_TARGET")/.kytkin-hub.new.$$"
cp "$BINARY" "$tmp_bin"
chmod 0755 "$tmp_bin"
mv -f "$tmp_bin" "$BIN_TARGET"

rm -rf "$WEB_TARGET"
install -d -m 0755 "$WEB_TARGET"
cp -a "$WEB_DIR"/. "$WEB_TARGET"/
chmod -R a+rX "$WEB_TARGET"

rm -rf "$CATALOG_TARGET"
install -d -m 0755 "$CATALOG_TARGET"
for dir in "$CATALOG_SRC"/*/; do
  [ -f "$dir/compose.yaml" ] || continue
  cp -a "$dir" "$CATALOG_TARGET/$(basename "$dir")"
done
chmod -R a+rX "$CATALOG_TARGET"

install -m 0644 "$UNIT_SRC" "$UNIT_FILE"

if [ ! -f "$ENV_FILE" ]; then
  cat > "$ENV_FILE" <<EOF
# Generated by Kytkin scripts/install-hub.sh.
KYTKIN_LISTEN_ADDR=$LISTEN_ADDR
KYTKIN_TOKEN=$TOKEN
KYTKIN_WEB_DIR=$WEB_TARGET
KYTKIN_CATALOG_DIR=$CATALOG_TARGET
KYTKIN_STATE_DIR=$STATE_DIR
KYTKIN_WOL_TARGET=255.255.255.255:9
KYTKIN_HEARTBEAT_TIMEOUT=20s
KYTKIN_WAKE_TIMEOUT=2m
# Optional override. The Hub learns the Node MAC automatically on check-in.
# KYTKIN_NODE_MAC=aa:bb:cc:dd:ee:ff
EOF
  chmod 0640 "$ENV_FILE"
  chown root:kytkin "$ENV_FILE"
else
  if is_placeholder_token "$(read_env_value "$ENV_FILE" KYTKIN_TOKEN)"; then
    set_env_value "$ENV_FILE" KYTKIN_TOKEN "$TOKEN"
  fi
  if [ "$TOKEN_SOURCE" = argument ]; then
    set_env_value "$ENV_FILE" KYTKIN_TOKEN "$TOKEN"
  fi
  if [ -n "$existing_listen" ] && [ "$LISTEN_ADDR" != "$existing_listen" ]; then
    set_env_value "$ENV_FILE" KYTKIN_LISTEN_ADDR "$LISTEN_ADDR"
  elif [ -z "$existing_listen" ]; then
    set_env_value "$ENV_FILE" KYTKIN_LISTEN_ADDR "$LISTEN_ADDR"
  fi
  set_env_value "$ENV_FILE" KYTKIN_WEB_DIR "$WEB_TARGET"
  set_env_value "$ENV_FILE" KYTKIN_CATALOG_DIR "$CATALOG_TARGET"
  set_env_value "$ENV_FILE" KYTKIN_STATE_DIR "$STATE_DIR"
  chmod 0640 "$ENV_FILE"
  chown root:kytkin "$ENV_FILE"
fi

"$BIN_TARGET" --env-file "$ENV_FILE" --check-config >/dev/null || fail "Hub configuration validation failed"

systemctl daemon-reload
if [ "$NO_START" -eq 0 ]; then
  systemctl enable kytkin-hub >/dev/null
  systemctl restart kytkin-hub
  sleep 1
  if ! systemctl is-active --quiet kytkin-hub; then
    if command -v journalctl >/dev/null 2>&1; then
      journalctl -u kytkin-hub -n 20 --no-pager >&2 || true
    fi
    fail "kytkin-hub failed to start"
  fi
fi

hub_host=${LISTEN_ADDR%:*}
hub_port=${LISTEN_ADDR##*:}
case "$hub_host" in
  0.0.0.0|::|"[::]"|"")
    detected=""
    if command -v ip >/dev/null 2>&1; then
      route_line=$(ip -4 route get 1.1.1.1 2>/dev/null | head -n 1 || true)
      if [[ "$route_line" =~ src[[:space:]]+([0-9.]+) ]]; then
        detected=${BASH_REMATCH[1]}
      fi
    fi
    if [ -z "$detected" ] && command -v hostname >/dev/null 2>&1; then
      for addr in $(hostname -I 2>/dev/null || true); do
        case "$addr" in
          *:*|127.*) continue ;;
          *) detected=$addr; break ;;
        esac
      done
    fi
    if [ -n "$detected" ]; then
      hub_host=$detected
    else
      hub_host=$(hostname 2>/dev/null || echo localhost)
    fi
    ;;
esac
HUB_URL="http://${hub_host}:${hub_port}"

SUCCESS=1
echo
echo "Kytkin Hub installed."
echo
echo "Hub listen address: $LISTEN_ADDR"
echo "Hub URL: $HUB_URL"
if [ "$TOKEN_SOURCE" = existing ]; then
  echo "Access token (unchanged, copy to Node and clients):"
else
  echo "Access token (copy to Node and clients):"
fi
echo
echo "  $TOKEN"
echo
if [ "$NO_START" -eq 0 ]; then
  echo "Service: kytkin-hub is enabled and running"
else
  echo "Service installed but not started (--no-start). Run: sudo systemctl enable --now kytkin-hub"
fi
case "$LISTEN_ADDR" in
  127.0.0.1:*|localhost:*)
    echo
    echo "Loopback only: clients on other machines cannot reach this Hub directly."
    echo "Set KYTKIN_LISTEN_ADDR in $ENV_FILE to a LAN or Tailscale address, or use a reverse proxy."
    ;;
  0.0.0.0:*|:::*|"[::]":*)
    echo
    echo "Listening on all interfaces. The Node URL above uses this machine's primary address."
    echo "If the Node reaches the Hub through Tailscale or another interface, pass that address instead."
    ;;
esac
node_install_base=$(release_base_for "$VERSION")
echo
echo "Copy this ready command to the Node machine:"
echo "  curl -fsSL $node_install_base/install-node.sh | sudo bash -s -- --hub-url $HUB_URL --token $TOKEN"
