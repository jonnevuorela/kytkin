# Run as root by the GOW entrypoint after system-services.sh starts NetworkManager.
# Epic treats NetworkManager's "limited" connectivity as offline. Enable and
# trigger the connectivity check before the launcher starts.
_kytkin_nm_i=0
while [ "$_kytkin_nm_i" -lt 15 ]; do
  _kytkin_nm_state=$(nmcli -g CONNECTIVITY general 2>/dev/null || true)
  case "$_kytkin_nm_state" in
    full) break ;;
  esac
  if [ "$_kytkin_nm_i" -eq 0 ] || [ $((_kytkin_nm_i % 5)) -eq 0 ]; then
    nmcli general connectivity check >/dev/null 2>&1 || true
  fi
  _kytkin_nm_i=$((_kytkin_nm_i + 1))
  sleep 1
done
unset _kytkin_nm_i _kytkin_nm_state
