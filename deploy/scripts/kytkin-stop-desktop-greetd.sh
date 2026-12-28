#!/bin/sh
# Stop greetd and terminate active Wayland/X11 sessions for Kytkin STREAM/LLM.
# Install as /usr/local/sbin/kytkin-stop-desktop and pair with:
#   KYTKIN_DESKTOP_STOP_CMD=/usr/local/sbin/kytkin-stop-desktop
#   KYTKIN_DESKTOP_START_CMD=systemctl start greetd
set -eu

systemctl stop greetd 2>/dev/null || true

for session in $(loginctl list-sessions --no-legend 2>/dev/null | awk '{print $1}'); do
  type=$(loginctl show-session "$session" -p Type --value 2>/dev/null || true)
  case "$type" in
    wayland|x11) loginctl terminate-session "$session" 2>/dev/null || true ;;
  esac
done

sleep 1
