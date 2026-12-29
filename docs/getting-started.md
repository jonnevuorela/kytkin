# Getting started

Kytkin has two parts: the **Hub** runs on a server and serves the panel, and
one **Node** runs on the machine you want to control. The Node opens an
outbound connection to the Hub, so it needs no inbound firewall ports.

## 1. Build

Requirements: Go 1.27+, Node 22+, pnpm 12+, Docker on the managed machine.

```sh
make build
```

`make build` checks for Go, Node and pnpm before starting and installs the
JavaScript workspace dependencies with `pnpm install --frozen-lockfile`.
Binaries are written to `bin/kytkin-hub` and `bin/kytkin-node`, and the web
panel to `client/web/dist`. If pnpm is unavailable, `make build-go` builds only
the Go binaries. Build the web panel on another machine with `make build-web`
and pass its directory to `install-hub.sh --web-dir DIR`.

## 2. Install the Hub

Run on the server:

```sh
sudo scripts/install-hub.sh --listen-addr 0.0.0.0:8788
```

`install-hub.sh` validates all dependencies first, installs atomically and rolls
back on failure. It generates a random access token, writes
`/etc/kytkin/hub.env`, enables and starts `kytkin-hub`, and prints the token for
copying to the Node and clients. The default listen address is
`127.0.0.1:8788`. Choose a LAN address such as `0.0.0.0:8788` or a Tailscale
address (`tailscale ip -4`) if other machines connect directly. Use `sudoedit
/etc/kytkin/hub.env` for manual edits.

## 3. Install the Node

Run on the managed machine using the ready command printed at the end of
`install-hub.sh`:

```sh
sudo scripts/install-node.sh --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>
```

Copy the real URL and token from the Hub installer output. Values containing
`<...>` placeholders are rejected before any changes are made. Without flags
the script reuses `/etc/kytkin/node.env` or prompts for values on a terminal.
It validates systemd, Docker and the Compose plugin, rolls back on failure,
prints the detected Node interface and MAC, and enables/starts the service.
Give the MAC to the Hub by setting `KYTKIN_NODE_MAC` with `sudoedit
/etc/kytkin/hub.env`, or let the Hub learn it automatically from the Node's
first check-in.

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
| `WOLF_STEAM_LIBRARY` | Host Steam directory containing `steamapps`. It defaults to `~/.steam/steam`, resolved by the host hook with a `~/.local/share/Steam` fallback |
| `WOLF_RENDER_NODE` | GPU render node, usually `/dev/dri/renderD128` |
| `WOLF_IMAGE_TAG` | Wolf image tag, e.g. `stable` |
| `KYTKIN_WOLF_HOSTNAME_PREFIX` | Container hostname prefix, default `kytkin` |
| `LUTRIS_IMAGE`, `HEROIC_IMAGE` | Launcher container images used when those launchers exist |

Press **Start**. The Node runs `services/stream/host/install`, which installs
udev rules, the Sway config and a Wolf app entry for each host launcher it
finds (Steam, Lutris and Heroic). Each app gets a stable hostname such as
`kytkin-steam`, so Steam Link keeps its pairing between sessions. Host game
libraries and Proton runtimes are mounted into the session. The desktop may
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
  valid. Install from the Store. It arrives disabled.
- **Visual editor**: **Services → New service** creates a custom Compose
  service. The editor builds the Compose file from forms. It is not a text
  editor. Saves are validated and the previous files are kept as `.bak`.
- **Host hooks**: if a service needs host integration beyond Compose, the
  package includes `host/install` (and optionally `host/activity`).

See [service-development.md](service-development.md) for the package format and
[networking.md](networking.md) for network options.

## 8. Uninstall

On the managed machine:

```sh
sudo scripts/uninstall-node.sh
```

On the Hub server:

```sh
sudo scripts/uninstall-hub.sh
```

The Node script stops installed Compose projects and removes the Node unit,
binary, catalog, config, state, udev rules and `/etc/wolf`. The Hub script
removes the Hub unit, binary, web panel, catalog, config, state and service
user.
