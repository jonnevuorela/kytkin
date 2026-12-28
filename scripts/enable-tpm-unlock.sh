#!/usr/bin/env bash
# Add the cryptsetup TPM2 token plugin and TSS libraries to the initramfs so
# the LUKS root can unlock without a passphrase after Wake-on-LAN / poweroff.
#
# Targets Arch/CachyOS/Omarchy with mkinitcpio (including omarchy-boot-rebuild).
# Dracut-based CachyOS installs are supported with an /etc/dracut.conf.d drop-in.
# The existing LUKS passphrase remains enrolled as fallback.
#
# Usage: sudo scripts/enable-tpm-unlock.sh
#        sudo scripts/enable-tpm-unlock.sh --remove
set -euo pipefail

MKINITCPIO_DROPIN=/etc/mkinitcpio.conf.d/99-kytkin-tpm.conf
DRACUT_DROPIN=/etc/dracut.conf.d/99-kytkin-tpm.conf

if [ "${EUID:-$(id -u)}" -ne 0 ]; then
  echo "run as root (sudo)" >&2
  exit 1
fi

use_mkinitcpio=0
use_dracut=0
if command -v mkinitcpio >/dev/null 2>&1 || command -v omarchy-boot-rebuild >/dev/null 2>&1; then
  use_mkinitcpio=1
elif command -v dracut >/dev/null 2>&1; then
  use_dracut=1
else
  echo "neither mkinitcpio nor dracut found; add the TPM token plugin and TSS libraries to your initramfs manually" >&2
  exit 1
fi

rebuild_boot() {
  if command -v omarchy-boot-rebuild >/dev/null 2>&1; then
    omarchy-boot-rebuild
  elif [ "$use_mkinitcpio" -eq 1 ] && command -v mkinitcpio >/dev/null 2>&1; then
    mkinitcpio -P
  elif command -v dracut >/dev/null 2>&1; then
    dracut --force --regenerate-all
  else
    echo "could not find a boot image rebuild tool" >&2
    return 1
  fi
}

if [ "${1:-}" = "--remove" ]; then
  rm -f "$MKINITCPIO_DROPIN" "$DRACUT_DROPIN"
  rebuild_boot
  echo "Removed TPM initramfs drop-in and rebuilt the boot image."
  echo "LUKS will ask for the passphrase again at boot."
  exit 0
fi

command -v cryptsetup >/dev/null 2>&1 || { echo "cryptsetup is required (Arch/CachyOS: sudo pacman -S cryptsetup)" >&2; exit 1; }

mapfile -t devices < <(lsblk -rpno NAME,FSTYPE | awk '$2 == "crypto_LUKS" { print $1 }')
[ "${#devices[@]}" -gt 0 ] || { echo "no LUKS devices found" >&2; exit 1; }
for dev in "${devices[@]}"; do
  if cryptsetup open --test-passphrase --token-only "$dev" >/dev/null 2>&1; then
    echo "TPM2 token unlocks $dev"
  else
    echo "TPM2 token does not unlock $dev (wrong PCRs or token missing); aborting" >&2
    echo "Run sudo scripts/tpm-enroll.sh --apply first, then retry." >&2
    exit 1
  fi
done

required_files=(
  /usr/lib/cryptsetup/libcryptsetup-token-systemd-tpm2.so
  /usr/lib/libtss2-esys.so.0
  /usr/lib/libtss2-mu.so.0
  /usr/lib/libtss2-rc.so.0
  /usr/lib/libtss2-sys.so.1
  /usr/lib/libtss2-tcti-device.so.0
)
for f in "${required_files[@]}"; do
  [ -e "$f" ] || { echo "missing initramfs dependency: $f" >&2; exit 1; }
done
shopt -s nullglob
systemd_libs=(/usr/lib/systemd/libsystemd-shared-*.so)
shopt -u nullglob
[ "${#systemd_libs[@]}" -gt 0 ] || { echo "missing /usr/lib/systemd/libsystemd-shared-*.so" >&2; exit 1; }

if [ "$use_mkinitcpio" -eq 1 ]; then
  mkdir -p "$(dirname "$MKINITCPIO_DROPIN")"
  cat > "$MKINITCPIO_DROPIN" <<'INNER'
# Installed by Kytkin scripts/enable-tpm-unlock.sh.
# Let cryptsetup in the busybox initramfs use the enrolled systemd-tpm2 token.
FILES+=(
  /usr/lib/cryptsetup/libcryptsetup-token-systemd-tpm2.so
  /usr/lib/systemd/libsystemd-shared-*.so
  /usr/lib/libtss2-esys.so.0
  /usr/lib/libtss2-mu.so.0
  /usr/lib/libtss2-rc.so.0
  /usr/lib/libtss2-sys.so.1
  /usr/lib/libtss2-tcti-device.so.0
)
MODULES+=(tpm_crb tpm_tis tpm_tis_core tpm)
INNER
  rm -f "$DRACUT_DROPIN"
  echo "Installed $MKINITCPIO_DROPIN"
else
  mkdir -p "$(dirname "$DRACUT_DROPIN")"
  install_items=()
  for f in "${required_files[@]}" "${systemd_libs[@]}"; do
    install_items+=("$(readlink -f "$f")")
  done
  {
    echo "# Installed by Kytkin scripts/enable-tpm-unlock.sh."
    echo 'add_drivers+=" tpm_crb tpm_tis tpm_tis_core tpm "'
    printf 'install_items+="'
    printf ' %s' "${install_items[@]}"
    echo ' "'
  } > "$DRACUT_DROPIN"
  rm -f "$MKINITCPIO_DROPIN"
  echo "Installed $DRACUT_DROPIN"
fi

rebuild_boot
echo
echo "Rebuilt the boot image."
echo "Keep the LUKS passphrase as fallback, reboot, and confirm the disk unlocks without a prompt."
echo "If it still asks for the passphrase, remove the drop-in with: sudo $0 --remove"
