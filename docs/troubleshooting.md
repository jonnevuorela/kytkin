# Troubleshooting streaming

Start with the read-only doctor script on the relevant machine:

```sh
sudo scripts/doctor.sh --master   # homelab server
sudo scripts/doctor.sh --slave    # gaming PC
sudo scripts/doctor.sh --all      # both roles on the same host
```

Use `sudo` so it can read `/etc/kytkin/*.env`, run `ethtool`, and inspect Docker.

## Pairing and browser problems

### `https://127.0.0.1:47984` fails / `ERR_BAD_SSL_CLIENT_AUTH_CERT` / `Load failed`

Port **47984 is HTTPS for paired Moonlight clients** and requires a client
certificate. It is not the web UI. Port **47989 HTTP** serves the pairing page,
and the URL is printed in Wolf's logs only after Moonlight starts pairing:

```sh
sudo scripts/wolf-pair.sh          # starts Wolf if needed and watches for the URL
sudo scripts/wolf-pair.sh --url    # print the latest URL from logs
```

Open the resulting `http://127.0.0.1:47989/pin/#<token>` (or the LAN/Tailscale
address variant) in Chrome on the gaming PC and enter Moonlight's 4-digit PIN.
If you opened 47984 in Ladybird/Chrome, that alone explains the TLS network
error; it is not a Wolf failure.

### Wolf logs URL contains `localhost` and another device cannot open it

Replace the host part with the gaming PC address: `http://<gaming-pc>:47989/pin/#<token>`.
`scripts/wolf-pair.sh` prints both the local and remote URL.

### Pairing page does not open or PIN is rejected

- Check Wolf is running and listening: `sudo docker ps --filter name=wolf` and
  `ss -ltn | grep -E ':(47984|47989|48010)\b'`.
- Use **http**, not https, and **47989**, not 47984.
- Trigger pairing again in Moonlight; old PINs/URLs expire.
- Check Wolf logs: `sudo docker logs --tail 100 wolf`.
- Verify the phone/Deck can reach the gaming PC on the LAN or Tailscale. Wolf
  requires TCP 47984, 47989, 48010 and UDP 47999, 48100, 48200 to be reachable.

## Stream black screen or wrong UI

### Local monitor is dark when STREAM is active

Expected. STREAM stops the local desktop and runs Wolf headless; the virtual
display is sent only to Moonlight. Use **Return to desktop** in the PWA/Decky,
or hold **Esc** or gamepad **Select** on the gaming PC for 3 seconds.

### Moonlight shows a black screen with a cursor after selecting an app

Wolf is pulling the app's Docker image on first use. Watch progress:

```sh
sudo docker logs -f wolf
```

Wait for the download; subsequent launches are much faster.

### Moonlight only shows Wolf UI and no proper Steam/gamepad app

Wolf's default `moonlight-profile-id` profile contains only Wolf UI and Test
ball; Steam lives under a separate `user` profile reached through Wolf UI, which
launches a desktop-like session. Put Steam directly in the default profile:

```sh
sudo scripts/wolf-configure-steam.sh
sudo docker compose --env-file /etc/kytkin/wolf.env \
  -f /etc/kytkin/wolf/compose.yaml restart wolf
```

The script adds **Steam** with `RUN_SWAY=true`, `STEAM_STARTUP_FLAGS=-bigpicture`
and a bar-less Sway config (`/etc/wolf/sway-steam.conf` mounted at
`/cfg/sway/config`), so Big Picture fills the stream without the Waybar bar. It
preserves paired clients and creates a backup of `config.toml`. The first
Steam launch may spend several minutes bootstrapping the Steam client; watch
`sudo docker logs -f <WolfSteam-...>`.

### Steam cannot see the host game library

Set `WOLF_STEAM_LIBRARY=/home/<user>/.local/share/Steam` in
`/etc/kytkin/wolf.env` and rerun `sudo scripts/wolf-configure-steam.sh`.
The script mounts `$WOLF_STEAM_LIBRARY/steamapps` at
`/home/retro/.local/share/Steam/steamapps`, mounts the library root at the same
absolute host path so the paths in `libraryfolders.vdf` resolve, and mounts the
host `config/`, `userdata/` and `local.vdf` so the container uses the same
Steam account/settings as the Omarchy desktop. Extra libraries listed in
`libraryfolders.vdf` are mounted as well. It removes an empty stale `~/.steam`
tree created by older Kytkin configs. Do not mount under
`/home/retro/.steam/steam/...`: the Fedora Steam image aborts when it sees a
real legacy directory there, which appears as a silent Steam crash. Ensure the
desktop Steam is not running at the same time during STREAM (the desktop is
stopped anyway).

The Steam container runs as uid/gid 1000; ensure the library is readable/writable
by `1000:1000`. If the Steam app still shows an empty library, open Steam →
Settings → Storage inside the stream and add the mounted library folder.

### Streamed gamepad also moves the host desktop

Install/update Wolf's virtual-controller isolation udev rules:

```sh
sudo scripts/install-wolf.sh
sudo udevadm control --reload-rules && sudo udevadm trigger
```

Make sure `/etc/udev/rules.d/85-wolf.rules` exists and contains the
`Wolf *virtual*` rules. A reboot is the surest way to apply them.

## Wolf will not start

### `Wolf did not become ready within 1m30s` or `wolf` container missing

Check in order:

1. Slave version and startup log:

   ```sh
   /usr/local/bin/kytkin-slave --version
   sudo journalctl -u kytkin-slave -n 80 --no-pager
   ```

   The startup line should include `wolf_up_cmd_set=true`. If it says `false`,
   an old slave binary is running or `KYTKIN_STREAM_UP_CMD` is missing. The
   canonical variables are `KYTKIN_STREAM_READY_ADDR`,
   `KYTKIN_STREAM_UP_CMD`, and `KYTKIN_STREAM_DOWN_CMD`; legacy
   `KYTKIN_KYTKIN_*`/`KYTKIN_WOLF_*` names are accepted as fallbacks only.

2. Compose file and env are readable by root and valid:

   ```sh
   sudo docker compose --env-file /etc/kytkin/wolf.env \
     -f /etc/kytkin/wolf/compose.yaml config
   ```

3. Start Wolf manually and inspect logs:

   ```sh
   sudo docker compose --env-file /etc/kytkin/wolf.env \
     -f /etc/kytkin/wolf/compose.yaml up -d
   sudo docker logs --tail 100 wolf
   sudo ss -ltn | grep -E ':(47984|47989|48010)\b'
   ```

4. Check Docker is active and the daemon is reachable:
   `systemctl status docker`, `/dev/dri/renderD128`, `/dev/uinput`, `/dev/uhid`.

If the slave binary is old, update it from the repository checkout (not a
script in `/tmp`, which may vanish after reboot):

```sh
make build-go
sudo scripts/install-slave.sh --binary bin/kytkin-slave
```

## Power, sleep, wake and restart

### Restart does nothing

The old slave build loaded `KYTKIN_REBOOT_CMD` as an empty string and silently
returned success. Check the binary version (0.1.4+ loads
`KYTKIN_REBOOT_CMD`, default `systemctl reboot`), update the slave, and verify:

```sh
sudo journalctl -u kytkin-slave -n 40 --no-pager
```

When you click Restart from a busy desktop, the UI first runs the short grace
countdown; after it finishes the slave announces `SLEEP`, runs
`systemctl reboot`, and the master adopts `DESKTOP` when the machine boots back.

### Wake machine does not wake the PC

1. On the gaming PC verify Wake-on-LAN is actually enabled on the NIC:

   ```sh
   sudo scripts/enable-wol.sh
   ethtool <iface> | grep -E 'Supports Wake-on|Wake-on'
   ```

   It must show `Wake-on: g` (magic packet). Re-run `enable-wol.sh` if the
   service unit is not active: `systemctl status kytkin-wol@<iface>.service`.

2. Compare the MAC in `/etc/kytkin/master.env` (`KYTKIN_SLAVE_MAC`) with the
   NIC address. `sudo scripts/doctor.sh` checks this automatically.

3. Make sure `KYTKIN_WOL_TARGET` is a directed subnet broadcast reachable from
   the server, e.g. `192.168.1.255:9`, not only `255.255.255.255:9`.

4. Check BIOS/UEFI Wake-on-LAN (and that ErP/deep sleep is not disabling the NIC).

### Waking from suspend works, wake from poweroff stops at LUKS

`systemctl suspend` keeps RAM and does not need disk unlock. A full poweroff
does. Enroll TPM2 (PCR 7) and install the initramfs drop-in:

```sh
sudo scripts/tpm-enroll.sh --apply
sudo scripts/enable-tpm-unlock.sh
sudo reboot   # verify once; keep the passphrase as fallback
```

On Arch/CachyOS/Omarchy the script uses `omarchy-boot-rebuild` when available,
otherwise `mkinitcpio -P`, or dracut if that is the boot tool. If TPM unlock
still prompts for the passphrase, remove the drop-in with
`sudo scripts/enable-tpm-unlock.sh --remove` and re-enroll after checking Secure
Boot/PCR state.

### Machine is stuck in STREAM or desktop did not come back

- Use **Return to desktop** in the PWA/Decky. It is also shown during wake/
  transition to STREAM.
- On the gaming PC hold **Esc** or gamepad **Select** for 3 seconds.
- If a stream transition failed, the slave now rolls back to the desktop and
  the master adopts `DESKTOP`; the UI shows the last transition error.
- In the direct Steam app, if a game and Steam look stacked, cycle them with
  Alt+Tab / Alt+Shift+Tab or F13/F14 mapped to back paddles in Steam Input.
  The Sway watcher focuses new game windows and refocuses Steam when the game
  window closes.
- The Xbox/Guide button is consumed by SteamOS Game Mode; map a back button or
  chord to Guide/Home in Moonlight's Steam Input layout.
- **Controller works in Steam Big Picture but not in a game**: look for
  `Couldn't open /dev/uinput for writing` in the container's Steam
  `logs/console_log.txt`. The direct Steam app must have `/dev/uinput` as a
  device and host `/dev/input` mounted; rerun
  `sudo scripts/wolf-configure-steam.sh` and `sudo scripts/doctor.sh --slave`.
  As a temporary fallback per game, choose *Disable Steam Input* in the game's
  controller properties so the game reads Wolf's virtual pad directly.
- If the desktop still does not return, inspect:

  ```sh
  sudo journalctl -u kytkin-slave -n 100 --no-pager
  sudo systemctl status greetd
  ```

  On Omarchy/greetd, `KYTKIN_DESKTOP_STOP_CMD` should point to
  `/usr/local/sbin/kytkin-stop-desktop` and `KYTKIN_DESKTOP_START_CMD` to
  `systemctl start greetd`.

### Grace countdown is too long or blocks too much

Set a shorter (or longer) default in `/etc/kytkin/master.env`, e.g.
`KYTKIN_GRACE_DURATION=5s`, and restart `kytkin-master`. The PWA/Decky use one
click to start the countdown and display the actual remaining time. Moving the
mouse or pressing a key during the countdown cancels it and activates a manual
hold (`KYTKIN_MANUAL_HOLD`, default 30m).

## Clients and packaging

### Decky plugin cannot reach the master / shows network error

Decky's CEF page is HTTPS and the master is plain HTTP; browser fetch is blocked
as mixed content. The plugin routes API calls through its Python `proxy`
callable — use the current ZIP and make sure the master URL and token are set in
the plugin's Connection settings. Do not add `fetch()` to `decky/src`.

### Decky update does not appear

Rebuild and republish with the script (it rebuilds `decky/dist` first):

```sh
pnpm --filter @kytkin/decky build
scripts/publish-decky-store.sh <new-version> http://<master>:8788/decky/kytkin-decky.zip
sudo scripts/install-master.sh --decky-dir dist/decky-store --no-restart
```

The version comes from the packaged `package.json`; bump it for every update.
`package-decky.sh` refuses to package stale `decky/dist` unless
`KYTKIN_ALLOW_STALE_DECKY=1`.

### PWA page zooms when pinching or double-tapping

The current web build sets `maximum-scale=1`, `user-scalable=no`,
`touch-action: pan-x pan-y`, `overscroll-behavior: none` and 16px form inputs.
Make sure the master serves the latest `client/web/dist` after rebuilding and
reload the PWA; the service worker is network-first, so an online reload picks
up the new build.

### Old client / missing buttons after update

The PWA caches assets in the service worker; reload online. For Decky, install
the new ZIP from `~/Downloads` or update via the custom store. For the AppImage,
rebuild with `pnpm --filter @kytkin/desktop build` and run the new file.
