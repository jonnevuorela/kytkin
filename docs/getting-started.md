# Getting started

Kytkin has two parts. The **Hub** runs on a server and serves the panel and API.
The **Node** runs on the machine you want to control and connects outbound to
the Hub, so it needs no inbound firewall ports.

Installers come from the latest GitHub release. They download and verify
release assets, check dependencies first and roll back on failure. Build and
development instructions are in [building.md](building.md).

## 1. Install the Hub

Run one of these on the server.

Tailscale address:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \
  | sudo bash -s -- --listen-addr "$(tailscale ip -4):8788"
```

LAN, all interfaces:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \
  | sudo bash -s -- --listen-addr 0.0.0.0:8788
```

Localhost only, behind a reverse proxy or Tailscale Serve:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \
  | sudo bash -s -- --listen-addr 127.0.0.1:8788
```

The installer generates a random token, writes `/etc/kytkin/hub.env`, enables
and starts `kytkin-hub`, and prints the token and Hub URL. It also prints a
ready Node install command. Use `sudoedit /etc/kytkin/hub.env` for manual edits.
Add `--version v0.2.0` to install a pinned release.

## 2. Install the Node

Run the ready command printed at the end of `install-hub.sh` on the managed
machine. Its general form is:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-node.sh \
  | sudo bash -s -- --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>
```

Copy the real URL and token from the Hub installer output. Values containing
`<...>` placeholders are rejected before any changes are made. The installer
validates systemd, Docker and the Compose plugin, rolls back on failure, prints
the detected Node interface and MAC, and enables/starts the service. Give the
MAC to the Hub by setting `KYTKIN_NODE_MAC` with `sudoedit /etc/kytkin/hub.env`,
or let the Hub learn it automatically from the Node's first check-in.

The Node stores installed services under `/etc/kytkin/services/` and state
under `/var/lib/kytkin/`. On first start it copies the shipped `stream` and
`llm` packages into `/etc/kytkin/services/` in the disabled state.

Power commands are selected automatically. Omarchy uses `omarchy-system` for
reboot and shutdown when an active desktop session is present, and falls back
to `systemctl`. `KYTKIN_SUSPEND_CMD`, `KYTKIN_REBOOT_CMD` and
`KYTKIN_POWEROFF_CMD` override the defaults.

## 3. Clients

- **Web panel**: served by the Hub at the Hub URL. Open it in a desktop or
  mobile browser, or install it as a PWA.
- **Decky plugin**: optional client for Steam Deck Game Mode. Download
  `kytkin-decky-v<version>.zip` from the release and install it with Decky
  Loader. It provides power controls, service start/stop/restart, a Moonlight
  shortcut button, stream addresses and an in-plugin updater.

Open the Hub URL in a browser and enter the access token. The **Overview** tab
shows power state, Wake/Sleep/Restart/Power off, active sleep inhibitors and the
event log. The **Services** tab lists installed services. The **Store** tab
lists bundled packages. The **Docs** tab repeats the core guide in the panel.

## 4. Updates

The Hub checks GitHub releases and shows an update banner in the web panel when a newer version exists. The banner lists the current Hub and Node versions and provides copyable update commands for each machine. Updates are not installed automatically. Set `KYTKIN_UPDATE_CHECK=false` in `/etc/kytkin/hub.env` to disable the check.

The Decky plugin checks GitHub releases itself, downloads the matching ZIP and opens the Decky Loader install prompt to update the plugin in place.

## 5. Stream service

The `stream` service wraps Wolf + Moonlight. Open **Services → Stream → Edit**
and check the Environment values:

| Value | Purpose |
| --- | --- |
| `WOLF_STEAM_LIBRARY` | Host Steam directory containing `steamapps`. Defaults to `~/.steam/steam`, resolved by the host hook with a `~/.local/share/Steam` fallback |
| `WOLF_RENDER_NODE` | GPU render node, usually `/dev/dri/renderD128` |
| `WOLF_IMAGE_TAG` | Wolf image tag, e.g. `stable` |
| `KYTKIN_WOLF_HOSTNAME_PREFIX` | Container hostname prefix, default `kytkin` |
| `LUTRIS_IMAGE`, `HEROIC_IMAGE` | Launcher container images used when those launchers exist |
| `EPIC_IMAGE` | Runtime image for the Epic Games Launcher AppImage, default `ghcr.io/games-on-whales/steam:fedora` |
| `EPIC_APPIMAGE_URL` | Official Epic Games Launcher AppImage URL downloaded by the host hook |

Press **Start**. The Node runs `services/stream/host/install`, which installs
udev rules, the Sway config, downloads the official Epic Games Launcher AppImage
to `/etc/wolf/epic` and writes a Wolf app entry for each host launcher it finds
(Steam, Lutris, Heroic and Epic Games). Each app gets a stable hostname such as
`kytkin-steam`, so Steam Link keeps its pairing between sessions. Host game
libraries, `~/Games` and Proton runtimes are mounted into the session. The
launcher containers use a bar-less Sway configuration without window title
borders and bundled app artwork. Wolf's Steam client data is kept separately
from desktop Steam, so log in to Steam once inside Wolf. The desktop may stay
running while streaming.

Pair Moonlight once in desktop mode:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/wolf-pair.sh | sudo bash
```

Or read the pairing URL from the Stream container logs. While Stream is running,
the service card in the web panel shows the Node's LAN and Tailscale streaming
addresses and the Wolf pairing URL when it is available. Use Copy in the web
panel or press the address row in the Decky plugin to copy it. Moonlight uses
the address in Add PC, and the pairing URL opens Wolf's pairing page.

While a Wolf session container is active, the Node inhibits sleep and Omarchy's
idle/lock cycle.

### Epic Games login and cloud saves

The Epic Games Launcher inside Wolf cannot open the host browser. While Stream
is running and the Epic Games app is open, press **Epic login link** on the
Stream card in the web panel. Open the link in any browser and sign in. The
browser then tries to reach `127.0.0.1` inside the Wolf container and shows a
connection error. Copy that address bar URL and paste it into the callback
field on the Stream card, then press **Complete login**.

The Stream package configures NetworkManager connectivity checking in the Epic
container so the launcher reports online and cloud saves work. Lutris uses its
gamepad UI. Epic Games and Heroic are desktop launchers, so the Stream package
runs a small gamepad bridge in their Sway session. While the launcher window is
focused, the left stick and D-pad move the pointer, A clicks, B sends Escape and
Y or Start sends Enter. The bridge pauses when a game window takes focus. Use **Kill Wolf
apps** on the Stream card or in the Decky plugin to force-stop and remove all
Wolf app containers if a game or launcher is left running.

## 6. LLM service

The `llm` service is a generic Compose wrapper around an OpenAI-compatible
server (Strata). Edit its image, host port and model directory in the
Environment tab, then press **Start**. It runs as an ordinary service and is
served directly on the host port you configure.

## 7. Adding services

- **Store**: packages under `services/` in the Kytkin repository. Adding one is
  a pull request that adds a directory and keeps `docker compose config`
  valid. Install from the Store. It arrives disabled.
- **Visual editor**: **Services → New service** creates a custom Compose
  service. The editor builds the Compose file from forms. It is not a text
  editor. Saves are validated and the previous files are kept as `.bak`.
- **Host hooks**: if a service needs host integration beyond Compose, the
  package includes `host/install` and optionally `host/activity`.

See [service-development.md](service-development.md) for the package format and
[networking.md](networking.md) for network options.

## 8. Uninstall

### Node on the managed machine

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/uninstall-node.sh \
  | sudo bash
```

The Node script stops installed Compose projects and removes the Node unit,
binary, catalog, config, state, udev rules and `/etc/wolf`.

### Hub on the server

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/uninstall-hub.sh \
  | sudo bash
```

The Hub script removes the Hub unit, binary, web panel, catalog, config, state
and service user.
