#!/usr/bin/env bash
# Read-only preflight/diagnostics for Kytkin streaming deployments.
# Run as root on the machine being checked for complete file access:
#   sudo scripts/doctor.sh [--master|--slave|--all]
set -euo pipefail

MODE=all
while [ "$#" -gt 0 ]; do
  case "$1" in
    --master) MODE=master; shift ;;
    --slave) MODE=slave; shift ;;
    --all) MODE=all; shift ;;
    -h|--help)
      echo "Usage: sudo scripts/doctor.sh [--master|--slave|--all]"
      exit 0
      ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

PASS=0
WARN=0
FAIL=0

ok()   { PASS=$((PASS + 1)); printf 'PASS  %s\n' "$*"; }
warn() { WARN=$((WARN + 1)); printf 'WARN  %s\n' "$*"; }
fail() { FAIL=$((FAIL + 1)); printf 'FAIL  %s\n' "$*"; }
info() { printf 'INFO  %s\n' "$*"; }
section() { printf '\n== %s ==\n' "$*"; }

env_get() {
  local file=$1 key=$2
  [ -r "$file" ] || return 1
  sed -n "s/^[[:space:]]*${key}=//p" "$file" | tail -n 1 | tr -d '\r'
}

env_has() {
  local file=$1 key=$2
  [ -r "$file" ] && grep -qE "^[[:space:]]*${key}=" "$file"
}

check_legacy_env() {
  local file=$1
  [ -r "$file" ] || return 0
  if grep -qE '^[[:space:]]*(WOLF_|KYTKIN_KYTKIN_)' "$file"; then
    warn "$file contains legacy WOLF_* or KYTKIN_KYTKIN_* variable names; rename to KYTKIN_* (legacy fallbacks exist for STREAM_* only)"
  fi
}

check_master() {
  section "Master role"
  local bin=/usr/local/bin/kytkin-master
  local env=/etc/kytkin/master.env
  if [ -x "$bin" ]; then
    ok "master binary: $("$bin" --version 2>/dev/null || echo unknown)"
  else
    fail "master binary missing at $bin"
  fi
  if systemctl is-active --quiet kytkin-master 2>/dev/null; then
    ok "kytkin-master service is active"
  else
    fail "kytkin-master service is not active (journalctl -u kytkin-master -n 60 --no-pager)"
  fi
  systemctl is-enabled --quiet kytkin-master 2>/dev/null && ok "kytkin-master is enabled" || warn "kytkin-master is not enabled at boot"

  if [ ! -r "$env" ]; then
    fail "cannot read $env (run doctor as root; copy deploy/env/master.env.example first)"
    return
  fi
  check_legacy_env "$env"

  local token listen mac target web decky upstream
  token=$(env_get "$env" KYTKIN_TOKEN || true)
  listen=$(env_get "$env" KYTKIN_LISTEN_ADDR || true)
  mac=$(env_get "$env" KYTKIN_SLAVE_MAC || true)
  target=$(env_get "$env" KYTKIN_WOL_TARGET || true)
  web=$(env_get "$env" KYTKIN_WEB_DIR || true)
  decky=$(env_get "$env" KYTKIN_DECKY_DIR || true)
  upstream=$(env_get "$env" KYTKIN_UPSTREAM_URL || true)

  [ -n "$token" ] && [ "$token" != "replace-with-a-long-random-token" ] && ok "KYTKIN_TOKEN is set" || fail "KYTKIN_TOKEN is missing or placeholder"
  if [ -z "$listen" ]; then
    warn "KYTKIN_LISTEN_ADDR is unset (master defaults to 127.0.0.1:8787)"
  else
    [ "$listen" = "127.0.0.1:8787" ] && warn "KYTKIN_LISTEN_ADDR is localhost-only; clients on Tailscale cannot connect" || ok "KYTKIN_LISTEN_ADDR=$listen"
  fi
  if printf '%s' "$mac" | grep -qiE '^([0-9a-f]{2}:){5}[0-9a-f]{2}$'; then
    ok "KYTKIN_SLAVE_MAC is set"
  else
    fail "KYTKIN_SLAVE_MAC is missing or invalid (gaming PC: sudo scripts/enable-wol.sh)"
  fi
  if [ -n "$target" ]; then
    ok "KYTKIN_WOL_TARGET=$target"
    case "$target" in
      255.255.255.255:*) warn "global broadcast WoL target; a directed subnet broadcast (for example 192.168.1.255:9) is more reliable on multi-NIC hosts" ;;
    esac
  else
    fail "KYTKIN_WOL_TARGET is missing"
  fi
  if [ -n "$web" ]; then
    [ -f "$web/index.html" ] && ok "web client installed at $web" || fail "web client missing at $web/index.html"
  else
    warn "KYTKIN_WEB_DIR is unset; master will not serve the PWA"
  fi
  if [ -n "$decky" ]; then
    if [ -f "$decky/index.json" ] && [ -f "$decky/versions.json" ] && [ -f "$decky/kytkin-decky.zip" ]; then
      ok "Decky custom store present at $decky"
    else
      warn "KYTKIN_DECKY_DIR set but store files are incomplete (run scripts/publish-decky-store.sh and pass --decky-dir to install-master.sh)"
    fi
  else
    info "KYTKIN_DECKY_DIR is unset (optional Decky store disabled)"
  fi
  [ -n "$upstream" ] && info "optional LLM upstream configured: $upstream" || info "LLM/Strata upstream not configured (streaming-only setup)"

  if [ -n "$token" ] && command -v curl >/dev/null 2>&1; then
    local host
    if [ -z "$listen" ] || [[ "$listen" == :* ]] || [[ "$listen" == 0.0.0.0:* ]]; then
      host="127.0.0.1:${listen##*:}"
      [ -n "$listen" ] || host="127.0.0.1:8787"
    elif [[ "$listen" == \[*\]:* ]]; then
      host="$listen"
    else
      host="$listen"
    fi
    if body=$(curl -fsS --max-time 3 -H "Authorization: Bearer $token" "http://$host/api/v1/status" 2>/dev/null); then
      presence=$(printf '%s' "$body" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("presence","?"), d.get("desired_mode","?"), sep="/")' 2>/dev/null || echo "?")
      ok "master API answers: $presence"
    else
      warn "master API did not answer on http://$host/api/v1/status"
    fi
  fi
}

check_slave() {
  section "Slave role"
  local bin=/usr/local/bin/kytkin-slave
  local env=/etc/kytkin/slave.env
  if [ -x "$bin" ]; then
    ok "slave binary: $("$bin" --version 2>/dev/null || echo unknown)"
  else
    fail "slave binary missing at $bin (sudo scripts/install-slave.sh --binary bin/kytkin-slave)"
  fi
  if systemctl is-active --quiet kytkin-slave 2>/dev/null; then
    ok "kytkin-slave service is active"
  else
    fail "kytkin-slave service is not active (journalctl -u kytkin-slave -n 80 --no-pager)"
  fi
  systemctl is-enabled --quiet kytkin-slave 2>/dev/null && ok "kytkin-slave is enabled" || warn "kytkin-slave is not enabled at boot"
  if journalctl -u kytkin-slave -n 80 --no-pager 2>/dev/null | grep -q 'wolf_up_cmd_set=false'; then
    fail "slave started with wolf_up_cmd_set=false: KYTKIN_STREAM_UP_CMD is not being read (update binary or fix env names)"
  fi
  if journalctl -u kytkin-slave -n 120 --no-pager 2>/dev/null | grep -q 'escape_hold=0s'; then
    info "stream escape gesture is disabled (KYTKIN_ESCAPE_HOLD=0)"
  fi

  if [ ! -r "$env" ]; then
    fail "cannot read $env (run doctor as root; copy deploy/env/slave.env.example first)"
    return
  fi
  check_legacy_env "$env"

  local required=(
    KYTKIN_MASTER_URL KYTKIN_TOKEN KYTKIN_STREAM_READY_ADDR
    KYTKIN_STREAM_UP_CMD KYTKIN_STREAM_DOWN_CMD
    KYTKIN_DESKTOP_STOP_CMD KYTKIN_DESKTOP_START_CMD
  )
  local key val
  for key in "${required[@]}"; do
    val=$(env_get "$env" "$key" || true)
    if [ -n "$val" ]; then
      ok "$key is set"
    else
      fail "$key is empty or missing"
    fi
  done
  for key in KYTKIN_SUSPEND_CMD KYTKIN_POWEROFF_CMD KYTKIN_REBOOT_CMD; do
    val=$(env_get "$env" "$key" || true)
    if [ -n "$val" ]; then
      ok "$key is set"
    else
      local default_cmd="systemctl ${key#KYTKIN_}"
      default_cmd="${default_cmd%_CMD}"
      default_cmd=$(printf '%s' "$default_cmd" | tr '[:upper:]' '[:lower:]')
      [ "$key" = "KYTKIN_REBOOT_CMD" ] && default_cmd="systemctl reboot"
      info "$key not set; slave uses built-in default ($default_cmd)"
    fi
  done

  local ready up down power
  ready=$(env_get "$env" KYTKIN_STREAM_READY_ADDR || true)
  [ "$ready" = "127.0.0.1:47984" ] && ok "stream readiness probe uses Wolf HTTPS port 47984" || warn "KYTKIN_STREAM_READY_ADDR=$ready (expected 127.0.0.1:47984)"
  up=$(env_get "$env" KYTKIN_STREAM_UP_CMD || true)
  down=$(env_get "$env" KYTKIN_STREAM_DOWN_CMD || true)
  printf '%s %s' "$up" "$down" | grep -q 'compose' && ok "STREAM commands use docker compose" || warn "STREAM commands do not look like docker compose commands"
  printf '%s' "$up" | grep -q '/etc/kytkin/wolf/compose.yaml' || warn "KYTKIN_STREAM_UP_CMD does not reference /etc/kytkin/wolf/compose.yaml"

  local stop_cmd
  stop_cmd=$(env_get "$env" KYTKIN_DESKTOP_STOP_CMD || true)
  case "$stop_cmd" in
    /*)
      if [ -x "$stop_cmd" ]; then ok "desktop stop command exists: $stop_cmd"; else fail "desktop stop command not executable: $stop_cmd"; fi
      ;;
  esac

  local hold keys
  hold=$(env_get "$env" KYTKIN_ESCAPE_HOLD || true)
  keys=$(env_get "$env" KYTKIN_ESCAPE_KEYS || true)
  if [ -z "$hold" ]; then
    ok "escape gesture: default hold 3s (${keys:-esc,select})"
  elif [ "$hold" = "0" ] || [ "$hold" = "0s" ]; then
    info "escape gesture disabled by KYTKIN_ESCAPE_HOLD=0"
  else
    ok "escape gesture: hold $hold (${keys:-esc,select})"
  fi
}

check_stream_runtime() {
  section "Docker and Wolf"
  if command -v docker >/dev/null 2>&1; then
    ok "docker: $(docker --version 2>/dev/null | head -n1)"
  else
    fail "docker is not installed"
    return
  fi
  systemctl is-active --quiet docker 2>/dev/null && ok "docker service is active" || fail "docker service is not active (sudo systemctl enable --now docker)"
  if docker info >/dev/null 2>&1; then
    ok "docker daemon is reachable"
  else
    fail "docker daemon is not reachable (run doctor as root or add the user to the docker group)"
    return
  fi
  docker compose version >/dev/null 2>&1 && ok "docker compose v2 is available" || fail "docker compose plugin is missing"

  local compose=/etc/kytkin/wolf/compose.yaml env=/etc/kytkin/wolf.env
  if [ -r "$compose" ] && [ -r "$env" ]; then
    if docker compose --env-file "$env" -f "$compose" config >/dev/null 2>&1; then
      ok "Wolf compose config is valid"
    else
      fail "Wolf compose config is invalid (docker compose --env-file $env -f $compose config)"
    fi
  else
    fail "missing $compose or $env (run sudo scripts/install-wolf.sh)"
  fi

  if docker inspect -f '{{.State.Running}}' wolf 2>/dev/null | grep -q true; then
    ok "Wolf container is running"
    if command -v ss >/dev/null 2>&1; then
      for port in 47984 47989 48010; do
        if ss -ltn 2>/dev/null | grep -qE "[:.]${port}[[:space:]]"; then
          ok "Wolf listens on TCP $port"
        else
          fail "Wolf is running but TCP $port is not listening"
        fi
      done
    fi
    if docker logs wolf 2>&1 | grep -qE 'http://[^ ]+:47989/pin/#'; then
      info "pairing URL found in Wolf logs (run: sudo scripts/wolf-pair.sh --url)"
    fi
  else
    info "Wolf container is not running (expected outside STREAM or desktop pairing)"
  fi

  local cfg=/etc/wolf/cfg/config.toml
  if [ -r "$cfg" ] && command -v python3 >/dev/null 2>&1; then
    if python3 - "$cfg" <<'PY' >/dev/null 2>&1
import sys, tomllib
with open(sys.argv[1], "rb") as f:
    d = tomllib.load(f)
p = next((x for x in d.get("profiles", []) if x.get("id") == "moonlight-profile-id"), None)
assert p and any(a.get("title") == "Steam" for a in p.get("apps", []))
PY
    then
      ok "Wolf default Moonlight profile has a direct Steam app"
    else
      fail "Wolf default Moonlight profile has no direct Steam app (run sudo scripts/wolf-configure-steam.sh)"
    fi
    if python3 - "$cfg" <<'PY' >/dev/null 2>&1
import sys, tomllib
with open(sys.argv[1], "rb") as f:
    d = tomllib.load(f)
p = next((x for x in d.get("profiles", []) if x.get("id") == "moonlight-profile-id"), None)
steam = next((a for a in p.get("apps", []) if a.get("title") == "Steam"), None)
assert steam
runner = steam.get("runner", {})
mounts = runner.get("mounts", [])
env = runner.get("env", [])
assert not any("/home/retro/.steam/steam/" in m for m in mounts)
assert any(str(e).startswith("RUN_SWAY=") and "true" in str(e).lower() for e in env)
assert not any(str(e).startswith("RUN_GAMESCOPE=") for e in env)
assert any(str(e).startswith("GOW_REQUIRED_DEVICES=") and "/dev/uinput" in str(e) for e in env)
assert any(":/cfg/sway/config:ro" in m for m in mounts)
assert any(":/usr/local/bin/kytkin-sway-watch:ro" in m for m in mounts)
assert any(":/dev/input:rw" in m for m in mounts)
assert any(":/home/retro/.local/share/Steam/steamapps:rw" in m for m in mounts)
devices = runner.get("devices", [])
assert any(str(d).startswith("/dev/uinput:") for d in devices)
PY
    then
      ok "Steam app uses Sway, custom Sway config, host library and Steam Input devices"
    else
      fail "Steam app config is outdated (run sudo scripts/wolf-configure-steam.sh)"
    fi
    if [ -r /etc/wolf/sway-steam.conf ] && ! grep -qE '^[[:space:]]*bar([[:space:]]|$)|waybar' /etc/wolf/sway-steam.conf && grep -q 'workspace_layout stacking' /etc/wolf/sway-steam.conf && grep -q 'fullscreen disabled' /etc/wolf/sway-steam.conf && grep -q 'titlebar_padding 0' /etc/wolf/sway-steam.conf && grep -q 'font pango:monospace 0.001' /etc/wolf/sway-steam.conf; then
      ok "/etc/wolf/sway-steam.conf hides Sway bars/title bars, stacks windows and keeps windows out of fullscreen"
    else
      fail "/etc/wolf/sway-steam.conf missing or outdated (run sudo scripts/install-wolf.sh or wolf-configure-steam.sh)"
    fi
    if [ -x /etc/wolf/kytkin-sway-watch.py ]; then
      ok "/etc/wolf/kytkin-sway-watch.py is installed"
    else
      fail "/etc/wolf/kytkin-sway-watch.py missing (run sudo scripts/install-wolf.sh or wolf-configure-steam.sh)"
    fi
    if find /etc/wolf -path '*/Steam/.steam/steam' -type d 2>/dev/null | grep -q .; then
      fail "stale non-symlink Steam/.steam/steam directory in /etc/wolf app state (rerun scripts/wolf-configure-steam.sh or clean empty legacy dirs)"
    else
      ok "no stale legacy Steam/.steam/steam directory in app state"
    fi
    paired=$(python3 - "$cfg" <<'PY' 2>/dev/null || echo "?"
import sys, tomllib
with open(sys.argv[1], "rb") as f:
    print(len(tomllib.load(f).get("paired_clients", [])))
PY
)
    [ "$paired" = "0" ] && info "no Moonlight clients paired yet (run sudo scripts/wolf-pair.sh)" || info "paired Moonlight clients: $paired"
  elif [ -r "$cfg" ]; then
    warn "$cfg exists but python3/tomllib is unavailable; cannot inspect Steam app"
  else
    warn "$cfg does not exist yet (run sudo scripts/wolf-configure-steam.sh)"
  fi

  section "Devices and udev"
  if ls /dev/dri/renderD* >/dev/null 2>&1; then ok "DRM render node present"; else fail "/dev/dri/renderD* missing"; fi
  [ -e /dev/uinput ] && ok "/dev/uinput present" || fail "/dev/uinput missing (modprobe uinput; install udev rules)"
  [ -e /dev/uhid ] && ok "/dev/uhid present" || warn "/dev/uhid missing (modprobe uhid; needed for DualSense emulation)"
  count=$(find /dev/input -maxdepth 1 -name 'event*' 2>/dev/null | wc -l | tr -d ' ')
  [ "${count:-0}" -gt 0 ] && ok "/dev/input event devices: $count" || fail "no /dev/input/event* devices"
  [ -f /etc/udev/rules.d/70-kytkin.rules ] && ok "70-kytkin.rules installed" || fail "70-kytkin.rules missing (sudo scripts/install-slave.sh)"
  if [ -f /etc/udev/rules.d/85-wolf.rules ]; then
    grep -q 'Wolf \*virtual\*' /etc/udev/rules.d/85-wolf.rules && ok "85-wolf.rules isolates Wolf virtual controllers" || warn "85-wolf.rules is outdated (reinstall with sudo scripts/install-wolf.sh)"
  else
    fail "85-wolf.rules missing (sudo scripts/install-wolf.sh)"
  fi
  [ -d /sys/module/uinput ] && ok "uinput module loaded" || warn "uinput module not loaded"
  [ -d /sys/module/uhid ] && ok "uhid module loaded" || warn "uhid module not loaded"

  section "Wake-on-LAN and power"
  local iface="" master_env=/etc/kytkin/master.env
  if command -v ip >/dev/null 2>&1; then
    iface=$(ip route show default 2>/dev/null | awk '{for (i=1; i<=NF; i++) if ($i=="dev") {print $(i+1); exit}}')
  fi
  if [ -n "$iface" ] && command -v ethtool >/dev/null 2>&1; then
    local wake
    wake=$(ethtool "$iface" 2>/dev/null | awk -F: '/^[[:space:]]*Wake-on:/ {gsub(/ /,"",$2); print $2}' || true)
    if [ "$wake" = "g" ]; then
      ok "WoL enabled on $iface (Wake-on: g)"
    elif [ -n "$wake" ]; then
      fail "WoL not enabled on $iface (Wake-on: ${wake:-?}); run sudo scripts/enable-wol.sh"
    else
      warn "could not read Wake-on for $iface (run doctor as root)"
    fi
    if [ -r "$master_env" ]; then
      local mac
      mac=$(env_get "$master_env" KYTKIN_SLAVE_MAC || true)
      local cur
      cur=$(cat "/sys/class/net/$iface/address" 2>/dev/null || true)
      if [ -n "$mac" ] && [ "${mac,,}" = "${cur,,}" ]; then
        ok "master KYTKIN_SLAVE_MAC matches $iface"
      elif [ -n "$mac" ] && [ -n "$cur" ]; then
        fail "master KYTKIN_SLAVE_MAC does not match $iface MAC (rerun scripts/enable-wol.sh to display it)"
      fi
    fi
  else
    warn "could not determine default-route interface or ethtool is missing"
  fi
  if systemctl list-unit-files 'kytkin-wol@*.service' --no-legend 2>/dev/null | grep -q kytkin-wol; then
    if systemctl is-active --quiet "kytkin-wol@${iface:-none}.service" 2>/dev/null; then
      ok "kytkin-wol@${iface}.service is active"
    else
      warn "kytkin-wol template installed but kytkin-wol@${iface:-IFACE}.service is not active"
    fi
  else
    warn "kytkin-wol@.service not installed (run sudo scripts/enable-wol.sh)"
  fi

  section "LUKS and TPM"
  local luks
  luks=$(lsblk -rpno NAME,FSTYPE 2>/dev/null | awk '$2 == "crypto_LUKS" {print $1}' || true)
  if [ -z "$luks" ]; then
    info "no LUKS devices detected"
  else
    local dev
    for dev in $luks; do
      if command -v cryptsetup >/dev/null 2>&1 && cryptsetup luksDump "$dev" 2>/dev/null | grep -q systemd-tpm2; then
        ok "LUKS $dev has a systemd-tpm2 token"
      else
        warn "LUKS $dev has no systemd-tpm2 token (run sudo scripts/tpm-enroll.sh --apply; passphrase required after cold boot/WoL)"
      fi
    done
    if [ -f /etc/mkinitcpio.conf.d/99-kytkin-tpm.conf ]; then
      ok "TPM initramfs drop-in installed"
    else
      warn "TPM initramfs drop-in missing (run sudo scripts/enable-tpm-unlock.sh; required for unattended unlock after poweroff/WoL)"
    fi
    if command -v omarchy-boot-rebuild >/dev/null 2>&1; then
      info "boot rebuild helper: omarchy-boot-rebuild"
    elif command -v mkinitcpio >/dev/null 2>&1; then
      info "boot rebuild helper: mkinitcpio -P"
    elif command -v dracut >/dev/null 2>&1; then
      info "boot rebuild helper: dracut --force --regenerate-all"
    fi
  fi
}

section "System"
if [ -r /etc/os-release ]; then
  . /etc/os-release
  info "OS: ${PRETTY_NAME:-unknown}"
  case " ${ID:-} ${ID_LIKE:-} " in
    *arch*|*cachyos*|*omarchy*) ok "Arch-family distribution" ;;
    *) warn "primary tested target is Arch/CachyOS/Omarchy; verify package names and initramfs steps" ;;
  esac
fi
info "kernel: $(uname -srm)"
[ "$(id -u)" -eq 0 ] && ok "running as root (full checks)" || warn "not running as root; some files/ethtool checks may be skipped"

case "$MODE" in
  master) check_master ;;
  slave) check_slave; check_stream_runtime ;;
  all) check_master; check_slave; check_stream_runtime ;;
esac

printf '\nSummary: %d passed, %d warnings, %d failures\n' "$PASS" "$WARN" "$FAIL"
[ "$FAIL" -eq 0 ]
