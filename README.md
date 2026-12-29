# Kytkin

**LAN power and services, one switch.**

Kytkin is a lightweight control plane for a Linux machine on your local network.
The **Hub** provides a web panel and API. The **Node** runs on the managed
machine, handles Wake-on-LAN, suspend, reboot and shutdown, and manages Docker
Compose services.

There are no special stream or LLM modes. Wolf, Strata and anything else are
ordinary service packages. Kytkin adds a Store entry, a visual Compose editor,
health monitoring, host setup hooks and sleep inhibition around them.

Kytkin does not require Kubernetes or Tailscale. Tailscale, WireGuard and plain
LAN networking all work. See [docs/networking.md](docs/networking.md).

## Components

| Path | Role |
| --- | --- |
| `protocol/` | Shared wire types |
| `wol/` | Wake-on-LAN packets |
| `servicespec/` | Service package metadata reader |
| `hub/` | Hub API, SSE stream, Store catalog, web panel server |
| `node/` | Power commands, service reconciler, host hooks, sleep inhibition |
| `client/core` | React UI shared by the web and desktop clients |
| `client/web` | Installable web panel |
| `client/desktop` | Electron shell |
| `decky/` | Optional Decky Loader plugin |
| `services/` | Shipped service packages: `stream`, `llm`, `example` |
| `deploy/` | systemd units and environment templates |
| `scripts/` | Hub/Node install and Moonlight pairing helpers |
| `docs/` | Setup, service development and networking guides |

## Quick start

Requirements: Go 1.27+, Node 22+, pnpm 12+.

```sh
make build     # requires go, node and pnpm
make mock
```

Web builds run `pnpm install --frozen-lockfile` automatically. To build only
the Go binaries without pnpm, run `make build-go`.

`make mock` runs the Hub with a simulated Node on `http://127.0.0.1:8788` using
token `dev` and the service catalog from `services/`. Open the web UI with:

```sh
pnpm --filter @kytkin/web dev
```

For the production web build served by the Hub:

```sh
make build
KYTKIN_TOKEN=dev KYTKIN_CATALOG_DIR="$PWD/services" \
KYTKIN_WEB_DIR="$PWD/client/web/dist" ./bin/kytkin-hub --mock
```

## Install on real machines

Full instructions are in [docs/getting-started.md](docs/getting-started.md).

Hub on a server:

```sh
sudo scripts/install-hub.sh --listen-addr 0.0.0.0:8788
```

The installer generates a random token, prints it for copying, writes
`/etc/kytkin/hub.env`, and rolls back on failure. The default listen address is
`127.0.0.1:8788`. Use a LAN or Tailscale address when the Node connects from
another machine.

Node on the managed machine. Copy the complete ready command printed by
`install-hub.sh`. These placeholders are rejected if pasted unchanged:

```sh
sudo scripts/install-node.sh --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>
```

The Node installer validates systemd and Docker, prints the detected Node MAC
and enables the service. The Hub learns the MAC automatically on check-in, or
you can set `KYTKIN_NODE_MAC` in `/etc/kytkin/hub.env` with `sudoedit`.

Services are managed from the web panel. `Stream` and `LLM` are preinstalled in
the disabled state. Custom services can be created with the visual editor, and
Store packages are installed from the `services/` catalog.

## Service packages

Each package is a Docker Compose project with an `x-kytkin` metadata block:

```yaml
x-kytkin:
  apiVersion: kytkin/v1
  title: My service
  icon: icon.svg
  inhibit: while-running
services:
  app:
    image: example/app:1.2.3
    restart: unless-stopped
```

Host-specific work belongs in optional `host/install`, `host/uninstall` and
`host/activity` scripts inside the package. The full format, editor rules and
Store policy are documented in [docs/service-development.md](docs/service-development.md)
and in the **Docs** tab of the web panel.

## Uninstall

```sh
sudo scripts/uninstall-node.sh
sudo scripts/uninstall-hub.sh
```

The scripts stop and remove the service, binaries, catalog, configuration and
state. The Node script also stops installed Compose projects and removes the
Kytkin udev rules and `/etc/wolf`.
