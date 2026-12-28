#!/usr/bin/env bash
# Read-only environment probe for a Wolf Control machine.
# Prints a Markdown block. No hostnames, addresses, usernames or secrets are included.
set -u

section() { printf '\n### %s\n\n' "$1"; }
have() { command -v "$1" >/dev/null 2>&1; }
version_line() {
  if have "$1"; then
    "$@" 2>/dev/null | head -n 1
  else
    echo "missing"
  fi
}

echo '```text'
echo "wolf-control probe"
echo "kernel: $(uname -srm)"
if [ -r /etc/os-release ]; then
  echo "os: $(. /etc/os-release; echo "${PRETTY_NAME:-unknown}")"
fi

section "CPU and memory"
if have lscpu; then
  lscpu | grep -E 'Model name|^CPU\(s\)|Thread\(s\) per core|Core\(s\) per socket' | sed 's/  */ /g'
fi
if have free; then
  free -h | sed -n '1,2p'
fi

section "Disks"
if have lsblk; then
  lsblk -o NAME,SIZE,FSTYPE,TYPE,MOUNTPOINTS | sed -n '1,25p'
fi
df -h / 2>/dev/null | tail -n 1

section "GPU and media devices"
if have lspci; then
  lspci -nnk | grep -A2 -E 'VGA|Display|3D' | sed -n '1,12p'
fi
ls -l /dev/dri 2>/dev/null || echo "no /dev/dri"
for d in /dev/uinput /dev/uhid /dev/tpm0 /dev/tpmrm0; do
  [ -e "$d" ] && echo "present: $d" || echo "missing: $d"
done

section "Input devices"
if [ -d /dev/input ]; then
  echo "event devices: $(find /dev/input -maxdepth 1 -name 'event*' 2>/dev/null | wc -l)"
else
  echo "no /dev/input"
fi

section "Network and Wake-on-LAN"
for iface in /sys/class/net/*; do
  name=$(basename "$iface")
  [ "$name" = "lo" ] && continue
  state=$(cat "$iface/operstate" 2>/dev/null || echo unknown)
  wakeup=$(cat "$iface/device/power/wakeup" 2>/dev/null || echo n/a)
  echo "$name: state=$state wakeup=$wakeup"
done
if have ethtool; then
  for iface in /sys/class/net/*; do
    name=$(basename "$iface")
    [ "$name" = "lo" ] && continue
    ethtool "$name" 2>/dev/null | grep -E 'Supports Wake-on|Wake-on' | sed "s/^/$name: /"
  done
else
  echo "ethtool missing"
fi

section "Boot, TPM and disk encryption"
if have bootctl; then
  bootctl status 2>/dev/null | grep -E 'Secure Boot|TPM2 Support|Boot Loader' | head -n 4
fi
if have systemd-cryptenroll; then echo "systemd-cryptenroll: present"; else echo "systemd-cryptenroll: missing"; fi
if have cryptsetup; then
  echo "cryptsetup: $($(command -v cryptsetup) --version 2>/dev/null | head -n 1)"
fi
if [ -r /etc/crypttab ]; then
  echo "crypttab entries: $(grep -vcE '^\s*(#|$)' /etc/crypttab 2>/dev/null || echo 0)"
fi

section "Container runtime"
for c in docker podman; do
  if have "$c"; then
    echo "$c: $($c --version 2>/dev/null | head -n 1)"
  else
    echo "$c: missing"
  fi
done
if have systemctl; then
  echo "services: docker=$(systemctl is-active docker 2>/dev/null || true) tailscaled=$(systemctl is-active tailscaled 2>/dev/null || true)"
fi

section "Toolchain"
for tool in go node npm pnpm tailscale git; do
  if have "$tool"; then
    echo "$tool: $($tool --version 2>/dev/null | head -n 1)"
  else
    echo "$tool: missing"
  fi
done

section "Display session"
echo "session: ${XDG_SESSION_TYPE:-unknown} desktop: ${XDG_CURRENT_DESKTOP:-unknown}"

section "Steam library"
for dir in "$HOME/.local/share/Steam/steamapps" "$HOME/.steam/steam/steamapps"; do
  if [ -d "$dir" ]; then
    echo "steamapps: present"
    [ -f "$dir/libraryfolders.vdf" ] && grep -E '"path"' "$dir/libraryfolders.vdf" | sed 's/^\s*//'
    du -sh "$dir" 2>/dev/null | awk '{print "size: "$1}'
    break
  fi
done

section "OpenAI-compatible upstream"
if have curl; then
  code=$(curl -s -m 3 -o /dev/null -w '%{http_code}' http://127.0.0.1:8080/v1/models || true)
  echo "http://127.0.0.1:8080/v1/models -> ${code:-no response}"
else
  echo "curl missing"
fi
echo '```'
