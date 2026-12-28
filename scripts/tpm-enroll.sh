#!/usr/bin/env bash
# Enroll a TPM2 key (PCR 7, no PIN) for every LUKS container on this host so
# the disk can be unlocked without a passphrase after Wake-on-LAN.
#
# This only enrolls the token. The boot chain must also be told to use it,
# usually by adding `tpm2-device=auto` to the LUKS entry in /etc/crypttab or to
# the rd.luks.options=... kernel command line. Keep the existing passphrase as
# a fallback and test a reboot before relying on unattended wake.
#
# Usage: sudo scripts/tpm-enroll.sh              # list LUKS devices, change nothing
#        sudo scripts/tpm-enroll.sh --apply      # enroll TPM2 keys
set -euo pipefail

if [ "${EUID:-$(id -u)}" -ne 0 ]; then
  echo "run as root" >&2
  exit 1
fi

command -v systemd-cryptenroll >/dev/null 2>&1 || { echo "systemd-cryptenroll is not installed" >&2; exit 1; }
command -v lsblk >/dev/null 2>&1 || { echo "lsblk is not installed" >&2; exit 1; }

mapfile -t devices < <(lsblk -rpno NAME,FSTYPE | awk '$2 == "crypto_LUKS" { print $1 }')
if [ "${#devices[@]}" -eq 0 ]; then
  echo "no LUKS devices found"
  exit 0
fi

echo "LUKS devices:"
printf '  %s\n' "${devices[@]}"

if [ "${1:-}" != "--apply" ]; then
  echo
  echo "Dry run. Re-run with --apply to enroll a TPM2 token (PCR 7) on each device."
  exit 0
fi

for dev in "${devices[@]}"; do
  echo "Enrolling ${dev}"
  systemd-cryptenroll --tpm2-device=auto --tpm2-pcrs=7 "${dev}"
done

echo
echo "Done. Make sure tpm2-device=auto is set for these volumes in /etc/crypttab"
echo "or in rd.luks.options, keep the passphrase fallback, then reboot and test."
