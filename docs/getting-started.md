# Streaming setup guide

This is the end-to-end guide for a **streaming-focused** Kytkin setup:

- a homelab server running the Kytkin **master**
- a gaming PC (Arch Linux / CachyOS / Omarchy) running the **slave**, Docker and Wolf
- a Steam Deck or other client running Moonlight, with Decky and/or the PWA

Wake-on-LAN, sleep, reboot, stream exit and Moonlight pairing are covered.
The optional Strata/LLM add-on lives in [llm-strata.md](llm-strata.md); nothing
in this guide requires it.

Every host name, IP address, MAC address and token below is a placeholder.
Host-specific values belong in `/etc/kytkin/*.env`, never in git.

## 1. Prerequisites

### Homelab server

- Linux with systemd
- Tailscale (recommended) or another private network between server, gaming PC and clients
- Git, Go 1.27+ and Node 22+ / pnpm 12+ if building from source on the server
- A shared bearer token, for example from `openssl rand -hex 24`

### Gaming PC (Arch / CachyOS / Omarchy)

- Arch-family Linux with systemd; see [distros.md](distros.md) for CachyOS/Omarchy notes
- Docker Engine with the Compose v2 plugin (rootful Docker)
- `ethtool`, `cryptsetup` (if the disk is encrypted)
- `/dev/uinput` and `/dev/uhid`; both are loaded and given udev rules by the install scripts
- A desktop session that can be stopped and started from systemd/loginctl
- Wake-on-LAN enabled in BIOS/UEFI and on the wired NIC
- For unattended wake from full poweroff: LUKS TPM2 enrollment (see section 7)

### Client

- Moonlight (Steam Deck or another device)
- Optional: Decky Loader for the Kytkin Steam Deck plugin
- Optional: a phone/browser for the PWA served by the master

## 2. Build the artifacts

On a development machine or on the server:

```sh
git clone <your-kytkin-repo-url> kytkin
cd kytkin
make build                 # Go binaries in bin/, PWA, Decky bundle
# optional desktop shell:
make build-desktop-ui
```

Artifacts used by the scripts:

- `bin/kytkin-master`, `bin/kytkin-slave`
- `client/web/dist/` (PWA)
- `dist/decky-store/` after running `scripts/publish-decky-store.sh`

## 3. Homelab server (master)

On the server, from the checkout:

```sh
sudo scripts/install-master.sh \
  --binary bin/kytkin-master \
  --web-dir client/web/dist
```

The install script creates the `kytkin` user, `/etc/kytkin` and `/usr/local/bin/kytkin-master`.
Create `/etc/kytkin/master.env` from the template and edit:

- `KYTKIN_LISTEN_ADDR`: bind to the server's Tailscale address, e.g. `100.64.0.10:8788`
- `KYTKIN_TOKEN`: long random token; the slave and clients must use the same value
- `KYTKIN_SLAVE_MAC` and `KYTKIN_WOL_TARGET`: from the gaming PC's `scripts/enable-wol.sh`
  (or `ip link`). Use a directed subnet broadcast such as `192.168.1.255:9` when
  the server has multiple interfaces.
- `KYTKIN_ROUTE_HINT`: the gaming PC address clients should use for Moonlight
  (Tailscale IP or LAN IP)

Then enable and start the service:

```sh
sudo install -d -m 0750 /etc/kytkin
sudo install -m 0640 deploy/env/master.env.example /etc/kytkin/master.env
sudo editor /etc/kytkin/master.env
sudo systemctl enable --now kytkin-master
sudo scripts/doctor.sh --master
```

If `/etc/kytkin/master.env` already exists, edit it in place; do not overwrite a
working configuration.

Serve the PWA from `KYTKIN_WEB_DIR`. Open `http://<master>:<port>/` in a browser,
enter the token and confirm the machine state appears.

Optional Decky custom store on the master:

```sh
pnpm --filter @kytkin/decky build
scripts/publish-decky-store.sh 0.1.4 http://<master>:8788/decky/kytkin-decky.zip
sudo scripts/install-master.sh --decky-dir dist/decky-store --no-restart
```

Then set `http://<master>:8788/decky/plugins` once in Decky Loader → Store → Custom.

## 4. Gaming PC: packages and Wolf

Install prerequisites (Arch / CachyOS / Omarchy):

```sh
sudo pacman -S --needed docker docker-compose ethtool cryptsetup
sudo systemctl enable --now docker
```

Membership in the `docker` group is optional and only for inspecting logs as a
normal user; the slave itself runs as root.

From the Kytkin checkout, install Wolf's config, udev rules and helper:

```sh
sudo scripts/install-wolf.sh --greetd
```

`--greetd` installs `/usr/local/sbin/kytkin-stop-desktop` for Omarchy/greetd.
On CachyOS with GDM/SDDM/LightDM, skip `--greetd` and set desktop commands in
`/etc/kytkin/slave.env` to your display manager's stop/start commands
(see [distros.md](distros.md)).

Edit `/etc/kytkin/wolf.env`:

```sh
WOLF_IMAGE_TAG=stable
WOLF_RENDER_NODE=/dev/dri/renderD128
WOLF_STEAM_LIBRARY=/home/<user>/.local/share/Steam
```

Configure the direct, gamepad-friendly Steam app in Wolf's default Moonlight
profile:

```sh
sudo scripts/wolf-configure-steam.sh
```

This adds **Steam (Big Picture, Sway without a bar)** directly to the Moonlight
app list. It mounts the host Steam library (`steamapps`), `config/` and
`userdata/`, the extra library paths from `libraryfolders.vdf`, and the bar-less
`/etc/wolf/sway-steam.conf` as `/cfg/sway/config`. The result should use the
same Steam account and installed games as your desktop Steam. (The Fedora Steam
image treats a real `~/.steam/steam` directory as a legacy install and aborts
during container init, so do not mount under `~/.steam/steam`.) It preserves
existing `paired_clients`, certificates, profiles and `uuid`. The script creates
a timestamped backup `/etc/wolf/cfg/config.toml.bak-*` before editing.

If `steamapps` is owned by another user, Wolf's Steam container expects uid/gid
`1000:1000`; fix ownership/permissions on the library if needed.

## 5. Gaming PC: slave agent

Create `/etc/kytkin/slave.env` from `deploy/env/slave.env.example`:

```sh
sudo install -d -m 0750 /etc/kytkin
sudo install -m 0600 deploy/env/slave.env.example /etc/kytkin/slave.env
sudo editor /etc/kytkin/slave.env
```

Important values:

- `KYTKIN_MASTER_URL` and `KYTKIN_TOKEN`: must match the master
- `KYTKIN_STREAM_UP_CMD` / `KYTKIN_STREAM_DOWN_CMD`: defaults use
  `/etc/kytkin/wolf/compose.yaml` and `/etc/kytkin/wolf.env`
- `KYTKIN_DESKTOP_STOP_CMD` / `KYTKIN_DESKTOP_START_CMD`: desktop session control
- `KYTKIN_SUSPEND_CMD`, `KYTKIN_POWEROFF_CMD`, `KYTKIN_REBOOT_CMD`: do not leave empty
- `KYTKIN_ESCAPE_HOLD=3s`, `KYTKIN_ESCAPE_KEYS=esc,select`: leave STREAM by
  holding Esc or gamepad Select for 3 seconds

Install the slave (build first with `make build-go` or let the script find
`bin/kytkin-slave`):

```sh
sudo scripts/install-slave.sh --binary bin/kytkin-slave
sudo scripts/doctor.sh --slave
```

The script replaces the binary atomically, installs systemd and udev rules,
restarts `kytkin-slave`, and prints the version. Never copy update scripts into
`/tmp`; `/tmp` can be cleared on reboot. Keep the checkout or use the scripts
from the repository.

## 6. First pairing in desktop mode

Do the first Moonlight pairing **while the desktop is still running**.

```sh
sudo scripts/wolf-pair.sh
```

The script starts Wolf without stopping the desktop, waits for the HTTP/HTTPS
ports, and watches Wolf's logs for a pairing URL. Then:

1. On the Steam Deck/phone, open Moonlight → Add PC → enter the gaming PC
   address (`KYTKIN_ROUTE_HINT`, Tailscale or LAN IP) → start pairing. Moonlight
   shows a 4-digit PIN.
2. `wolf-pair.sh` prints a URL like
   `http://127.0.0.1:47989/pin/#<token>` (and the LAN/Tailscale variant).
3. Open that URL in **Chrome on the gaming PC** and enter the PIN. Do **not**
   open `https://...:47984` in a browser; 47984 is the paired-client HTTPS port
   and returns TLS client-certificate errors.
4. Moonlight should now list apps: **Steam**, **Wolf UI** and **Test ball**.
   Try **Test ball** first if you want to verify video and audio; then try
   **Steam** for the Sway Big Picture gamepad UI (no Sway/Waybar bar).
5. The first launch of Steam may show a black/update screen for several minutes
   while Wolf pulls the image and Steam bootstraps its client (~500 MB update).
   Watch progress with `sudo docker logs -f wolf` or `sudo docker logs -f <WolfSteam-...>`.

Pairing is stored in `/etc/wolf/cfg/config.toml` and survives reboots.

To start Wolf without watching logs, or to stop it again:

```sh
sudo scripts/wolf-pair.sh --start-only
sudo scripts/wolf-pair.sh --url
sudo scripts/wolf-pair.sh --stop
```

The physical monitor stays dark during `STREAM`; that is expected because Wolf
is headless and the local desktop is stopped. The picture goes to Moonlight.

## 7. Wake-on-LAN, sleep, reboot and LUKS

On the gaming PC:

```sh
sudo scripts/enable-wol.sh
sudo scripts/enable-tpm-unlock.sh   # only if LUKS root; requires TPM2 enrollment
sudo scripts/doctor.sh --slave
```

`enable-wol.sh` enables NIC magic packets (`ethtool -s IFACE wol g`), installs
`kytkin-wol@IFACE.service` and prints the MAC address to copy into the master's
`KYTKIN_SLAVE_MAC`. Set `KYTKIN_WOL_TARGET` to the routed subnet broadcast, for
example `192.168.1.255:9`.

If the gaming PC has a LUKS root and you want Wake-on-LAN to reach the desktop
after a full poweroff, enroll a TPM2 token (once):

```sh
sudo scripts/tpm-enroll.sh --apply
sudo scripts/enable-tpm-unlock.sh
```

The passphrase remains enrolled as fallback. Test one reboot before relying on
unattended power-on. A suspended machine (`systemctl suspend`) wakes without
TPM unlock; a powered-off machine needs TPM/keyfile or manual unlock.

## 8. Using stream mode

From the PWA or Decky:

- **Start stream**: stops the local desktop, starts Wolf, waits for port 47984.
  If the desktop is active, the UI offers a short 5 second warning countdown
  (one click, movable mouse/keyboard cancels it and activates manual hold).
- **Return to desktop**: stops Wolf and starts the desktop session again.
  Also available while a transition to stream is in progress.
- **Esc / Select hold**: hold Esc (keyboard) or Select (gamepad) on the gaming
  PC for 3 seconds to leave STREAM locally.
- **Stacked Steam + game**: the direct Steam app uses Sway's stacking layout
  with fullscreen disabled and Sway's stacked title bars shrunk to an
  invisible 1px strip, so a launched game covers Steam full-workspace instead
  of tiling beside it, hiding under a fullscreen Steam window or losing space
  to title bars. Cycle windows with **Alt+Tab / Alt+Shift+Tab**. For
  controller-only cycling,
  map back paddles to **F13/F14** (keyboard keys) in the Moonlight shortcut's
  Steam Input layout on the Deck. When a game exits, Kytkin's Sway helper
  focuses Steam again.
- **Controller in games (Steam Input)**: the direct Steam container gets
  `/dev/uinput` and host `/dev/input`, so Steam Input can create its virtual
  gamepad and games receive controller input by default. This is a single-user
  Wolf workaround until Wolf routes Steam Input pads upstream.
- **Xbox/Guide button on Deck**: SteamOS reserves the Steam/Guide button in
  Game Mode, so Moonlight never receives it. Map a back button or chord in the
  Moonlight shortcut's Steam Input layout to **Guide/Home** (or to a spare key)
  to send a host-side Guide press.
- **Sleep / Restart / Wake machine**: explicit controls in both clients. Wake
  sends a Wake-on-LAN packet from `SLEEP` or `OFFLINE` back to the desktop.
- If a stream or LLM transition fails, the slave rolls the machine back to the
  desktop and the master adopts that mode instead of retrying forever. The UI
  shows the last transition error.

Useful checks while streaming:

```sh
sudo docker ps --filter name=wolf
sudo docker logs --tail 80 wolf
ss -ltn | grep -E ':(47984|47989|48010)\b'
```

Moonlight needs direct network reachability to the gaming PC ports 47984/tcp,
47989/tcp, 48010/tcp and 47999/udp, 48100/udp, 48200/udp. Use Tailscale or a
trusted LAN; never expose these ports to the public internet.

## 9. PWA and Decky client

- **PWA**: open `http://<master>:<port>/`, enter the token, add to home screen.
  The viewport and touch handling disable pinch/double-tap zoom so it behaves
  like an app rather than a zoomable web page.
- **Decky**: install `~/Downloads/kytkin-decky-v<version>.zip` from Decky Loader
  (Developer mode, Install from ZIP) or use the custom store URL from section 3.
  All API calls go through the plugin's Python proxy because Decky's CEF page is
  HTTPS while the master is plain HTTP.
- **Launch Moonlight** in Decky uses the Moonlight Non-Steam shortcut. The
  plugin auto-detects the AppID from Steam's `shortcuts.vdf` under
  `userdata/*/config/shortcuts.vdf` (most recently played Moonlight shortcut
  wins if there are several; `moonlight_appid` in the installed plugin's
  `config.json` or `KYTKIN_MOONLIGHT_APPID` overrides it). Without a Moonlight
  shortcut the plugin still shows the address and controls the machine.

## 10. Updating

For local builds on the current pre-1.0 workflow:

```sh
git pull
make build
# server:
sudo scripts/install-master.sh --binary bin/kytkin-master --web-dir client/web/dist
# gaming PC:
sudo scripts/install-slave.sh --binary bin/kytkin-slave
# Decky:
scripts/publish-decky-store.sh <version> http://<master>:8788/decky/kytkin-decky.zip
sudo scripts/install-master.sh --decky-dir dist/decky-store --no-restart
```

Copy the new zip to the Deck or let the custom store update it. `publish-decky-store.sh`
rebuilds the Decky bundle before packaging; `package-decky.sh` refuses a stale
`decky/dist`. Run `sudo scripts/doctor.sh` after every deployment.

## 11. Verification checklist

- [ ] `sudo scripts/doctor.sh --master` and `--slave` have no failures
- [ ] `https://<gaming-pc>:47984` is not used in a browser; pairing uses the
      `http://<gaming-pc>:47989/pin/#...` link from `wolf-pair.sh`
- [ ] Moonlight lists **Steam**, **Wolf UI**, **Test ball**
- [ ] Steam opens directly into Big Picture with gamepad control
- [ ] Gamepad in stream does not move the host desktop cursor
- [ ] STREAM stops the desktop and streams video/audio
- [ ] Return to desktop and Esc/Select 3 s restore the local desktop
- [ ] Sleep then Wake machine works; WoL from suspend works
- [ ] Restart actually reboots and returns to Desktop state
- [ ] Run `docs/troubleshooting.md` checks if any step fails
