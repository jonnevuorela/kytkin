# Getting started

Kytkin has two parts: the **Hub** runs on a server and serves the panel, and
one **Node** runs on the machine you want to control. The Node opens an
outbound connection to the Hub, so it needs no inbound firewall ports.

## 1. Build

Requirements: Go 1.27+, Node 22+, pnpm 12+, Docker on the managed machine.

```sh
make build
```

Binaries are written to `bin/kytkin-hub` and `bin/kytkin-node`.

## 2. Install the Hub

Run on the server:

```sh
sudo scripts/install-hub.sh --binary bin/kytkin-hub --web-dir client/web/dist
sudo editor /etc/kytkin/hub.env
sudo systemctl enable --now kytkin-hub
```

Set at least `KYTKIN_TOKEN`, `KYTKIN_NODE_MAC` and `KYTKIN_WOL_TARGET` in
`/etc/kytkin/hub.env`. `KYTKIN_LISTEN_ADDR=0.0.0.0:8787` is convenient on a
trusted LAN; use `127.0.0.1:8787` behind a TLS reverse proxy if you expose it
further. The same bundle installs the web panel and the `services/` catalog.

## 3. Install the Node

Run on the managed machine:

```sh
sudo scripts/install-node.sh --binary bin/kytkin-node
sudo editor /etc/kytkin/node.env
sudo systemctl enable --now kytkin-node
```

Set `KYTKIN_HUB_URL` and the same `KYTKIN_TOKEN` in `/etc/kytkin/node.env`.
The Node stores installed services under `/etc/kytkin/services/` and state
under `/var/lib/kytkin/`. On first start it copies the shipped `stream` and
`llm` packages into `/etc/kytkin/services/` in the disabled state.

Power commands are selected automatically: Omarchy uses `omarchy-system` for
reboot and shutdown when an active desktop session is present, and falls back
to `systemctl`. `KYTKIN_SUSPEND_CMD`, `KYTKIN_REBOOT_CMD` and
`KYTKIN_POWEROFF_CMD` override the defaults.

## 4. Open the panel

Open the Hub URL in a browser and enter the access token. The **Overview** tab
shows power state, Wake/Sleep/Restart/Power off, active sleep inhibitors and the
event log. The **Services** tab lists installed services. The **Store** tab
lists bundled packages. The **Docs** tab repeats the core guide in the panel.

## 5. Stream service

The `stream` service wraps Wolf + Moonlight. Open **Services → Stream → Edit**
and set the Environment values:

| Value | Purpose |
| --- | --- |
| `WOLF_STEAM_LIBRARY` | Host Steam directory containing `steamapps` |
| `WOLF_RENDER_NODE` | GPU render node, usually `/dev/dri/renderD128` |
| `WOLF_IMAGE_TAG` | Wolf image tag, e.g. `stable` |
| `KYTKIN_WOLF_HOSTNAME_PREFIX` | Container hostname prefix, default `kytkin` |
| `LUTRIS_IMAGE`, `HEROIC_IMAGE` | Launcher container images used when those launchers exist |

Press **Start**. The Node runs `services/stream/host/install`, which installs
udev rules, the Sway config and a Wolf app entry for each host launcher it
finds (Steam, Lutris and Heroic). Each app gets a stable hostname such as
`kytkin-steam`, so Steam Link keeps its pairing between sessions. Host game
libraries and Proton runtimes are mounted into the session; the desktop may
stay running while streaming.

Pair Moonlight once in desktop mode:

```sh
sudo scripts/wolf-pair.sh
```

Or read the pairing URL from the Stream container logs. While a Wolf session
container is active, the Node inhibits sleep and Omarchy's idle/lock cycle.

## 6. LLM service

The `llm` service is a generic Compose wrapper around an OpenAI-compatible
server (Strata). Edit its image, host port and model directory in the
Environment tab, then press **Start**. It runs as an ordinary service and is
served directly on the host port you configure.

## 7. Adding services

- **Store**: packages under `services/` in the Kytkin repository. Adding one is
  a pull request that adds a directory and keeps `docker compose config`
  valid. Install from the Store; it arrives disabled.
- **Visual editor**: **Services → New service** creates a custom Compose
  service. The editor builds the Compose file from forms; it is not a text
  editor. Saves are validated and the previous files are kept as `.bak`.
- **Host hooks**: if a service needs host integration beyond Compose, the
  package includes `host/install` (and optionally `host/activity`).

See [service-development.md](service-development.md) for the package format and
[networking.md](networking.md) for network options.
