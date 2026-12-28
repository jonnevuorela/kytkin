#!/usr/bin/env bash
# Let Omarchy's mkinitcpio encrypt hook use the TPM2 token enrolled with
# systemd-cryptenroll. The busybox initramfs needs the cryptsetup token plugin
# and the TSS libraries explicitly; the TPM drivers are built into this kernel.
#
# Usage: sudo scripts/enable-tpm-unlock.sh
#        sudo scripts/enable-tpm-unlock.sh --remove
#
# The passphrase stays enrolled as fallback. Test a reboot after applying.
set -euo pipefail

if [ "${EUID:-$(id -u)}" -ne 0 ]; then
  echo "run as root (sudo)" >&2
  exit 1
fi

DROPIN=/etc/mkinitcpio.conf.d/99-kytkin-tpm.conf

if [ "${1:-}" = "--remove" ]; then
  rm -f "$DROPIN"
  omarchy-boot-rebuild
  echo "Removed $DROPIN and rebuilt the boot image."
  exit 0
fi

if ! command -v cryptsetup >/dev/null || ! command -v omarchy-boot-rebuild >/dev/null; then
  echo "cryptsetup and omarchy-boot-rebuild are required" >&2
  exit 1
fi

mapfile -t devices < <(lsblk -rpno NAME,FSTYPE | awk '$2 == "crypto_LUKS" { print $1 }')
[ "${#devices[@]}" -gt 0 ] || { echo "no LUKS devices found" >&2; exit 1; }
for dev in "${devices[@]}"; do
  if cryptsetup open --test-passphrase --token-only "$dev" >/dev/null 2>&1; then
    echo "TPM2 token unlocks $dev"
  else
    echo "TPM2 token does not unlock $dev (wrong PCRs or token missing); aborting" >&2
    exit 1
  fi
done

cat > "$DROPIN" <<'INNER'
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

omarchy-boot-rebuild
echo
echo "Installed $DROPIN and rebuilt the boot image."
echo "Keep the LUKS passphrase as fallback, reboot, and confirm the disk unlocks without a prompt."
echo "If it still asks for the passphrase, remove the drop-in with: sudo $0 --remove"
