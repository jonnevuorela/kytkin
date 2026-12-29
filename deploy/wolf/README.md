# Wolf container

This directory defines the headless streaming host for the gaming machine. The
layout follows the Games on Whales Wolf quickstart, with the udev rules stored
in the repository so a new machine does not need to fetch them manually.

## Install on the gaming machine

From the Kytkin checkout, run:

```sh
sudo scripts/install-wolf.sh --greetd   # omit --greetd on non-greetd desktops
```

This installs `/etc/kytkin/wolf/compose.yaml`, creates `/etc/kytkin/wolf.env`
from the template if missing, installs
`/etc/udev/rules.d/70-kytkin.rules` and `85-wolf.rules`, loads `uinput`/`uhid`
and installs the Omarchy/greetd desktop-stop helper when requested.

Edit `/etc/kytkin/wolf.env` and set:

```sh
WOLF_STEAM_LIBRARY=/home/<user>/.local/share/Steam
WOLF_RENDER_NODE=/dev/dri/renderD128
```

Then configure the direct Steam Big Picture app and pair Moonlight **while the
desktop is still running**:

```sh
sudo scripts/wolf-configure-steam.sh
sudo scripts/wolf-pair.sh
```

`wolf-configure-steam.sh` writes `/etc/wolf/cfg/config.toml` (backup first) and
adds a Sway Steam Big Picture app directly to the default
`moonlight-profile-id` profile, preserving paired clients/certificates. It
mounts `/etc/wolf/sway-steam.conf` as `/cfg/sway/config` so the Sway/Waybar bar
is absent. `wolf-pair.sh` starts Wolf without stopping the desktop and prints
the pairing URL from Wolf's logs.

## Pairing Moonlight

1. In Moonlight: add the gaming PC address and start pairing. Moonlight shows a
   4-digit PIN.
2. `sudo scripts/wolf-pair.sh` (or `--url` if Wolf is already running and
   pairing was started) prints a URL like:

   ```
   http://127.0.0.1:47989/pin/#<token>
   ```

3. Open that URL in Chrome on the gaming PC and enter the PIN.

**Do not open port 47984 in a browser.** 47984 is the HTTPS port for paired
Moonlight clients (client-certificate TLS) and returns TLS errors in a normal
browser. Port 47989 HTTP is the pairing page. Pairing is stored in
`/etc/wolf/cfg/config.toml` and survives restarts.

The physical monitor stays dark during STREAM: the local desktop is stopped and
Wolf runs a headless virtual display streamed to Moonlight.

## Steam app and gamepad UI

The default Wolf config puts only Wolf UI and Test ball in the default profile;
the stock Steam entry lives under the separate `user` profile and is reached
through Wolf UI, which feels like a desktop session and has no host library
mounted. `scripts/wolf-configure-steam.sh` adds a direct **Steam** app with:

- `RUN_SWAY=true` and `STEAM_STARTUP_FLAGS=-bigpicture` — big picture UI in a
  Sway session
- `/etc/wolf/sway-steam.conf` mounted as `/cfg/sway/config` — copies of the
  image config with the Waybar/Sway bar removed, `workspace_layout stacking`,
  fullscreen disabled and Sway's stacked title bars shrunk to an invisible 1px
  strip, so a game covers Steam instead of hiding under a fullscreen Steam Big
  Picture window and stacked windows use the full workspace height. `Alt+Tab` /
  `Alt+Shift+Tab` (or `F13`/`F14` mapped in the Deck's Moonlight Steam Input
  layout) cycle stacked windows.
- `/etc/wolf/kytkin-sway-watch.py` mounted at
  `/usr/local/bin/kytkin-sway-watch` — focuses a newly launched game window and
  refocuses Steam automatically when the game exits
- `/dev/uinput` as a container device and host `/dev/input` mounted at
  `/dev/input` — lets Steam Input create its virtual gamepad inside the
  container so games receive controller input. This is Wolf's known
  [single-user workaround](https://github.com/games-on-whales/wolf/issues/81)
  (upstream Steam Input routing is not in Wolf stable yet); it exposes host
  input devices to the session container, which is acceptable while the host
  desktop is stopped for STREAM.
- host Steam `steamapps` mounted at `/home/retro/.local/share/Steam/steamapps`
- host Steam library root mounted at the same absolute path, so paths inside
  `libraryfolders.vdf` resolve; extra libraries from that file are mounted too
- host Steam `config/`, `userdata/` and `local.vdf` so the container uses the
  same account and settings as desktop Steam

`Wolf UI` and `Test ball` remain available as secondary apps. After editing the
config, restart Wolf (or let `wolf-configure-steam.sh` restart a running Wolf).
The Xbox/Guide button is reserved by SteamOS in Game Mode; map a back button or
chord to Guide/Home in Moonlight's Steam Input controller layout to send it to
the host.
The first Steam launch can show a black/update screen for several minutes while
Steam bootstraps its client; watch `sudo docker logs -f <WolfSteam-...>`.
A streamed gamepad should not control the host desktop; this is handled by
`85-wolf.rules`.

## Ports and network

Default ports: `47984/tcp` HTTPS (paired clients), `47989/tcp` HTTP/pairing,
`47999/udp` control, `48010/tcp` RTSP, `48100/udp` video, `48200/udp` audio.
Keep them on a trusted LAN or Tailscale; do not expose them to the public
internet.

Useful commands:

```sh
sudo scripts/wolf-pair.sh --start-only
sudo scripts/wolf-pair.sh --url
sudo scripts/wolf-pair.sh --stop
sudo docker logs --tail 100 wolf
sudo ss -ltn | grep -E ':(47984|47989|48010)\b'
```

## GPU notes

The default render node is `/dev/dri/renderD128`. On AMD (e.g. RDNA4/RX 9000)
the image's VA-API pipeline works with the host render node. Multi-GPU hosts
must set `WOLF_RENDER_NODE` explicitly and verify Vulkan/VA-API inside the
container. NVIDIA hosts need the NVIDIA Container Toolkit. The direct Steam app
uses Sway (not Gamescope) because Sway already worked reliably in Wolf UI with
the bar removed.
