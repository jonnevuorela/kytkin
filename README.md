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

## Install

Installers are downloaded from the latest GitHub release. They verify the
release checksums, check dependencies first and roll back on failure.

Hub on a server:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \
  | sudo bash -s -- --listen-addr "$(tailscale ip -4):8788"
```

The Hub installer generates a random token, prints the URL and token, and
prints a ready Node install command. Copy that command to the Node machine.
The general form is:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-node.sh \
  | sudo bash -s -- --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>
```

Placeholder values in angle brackets are rejected. The Node installer validates
systemd and Docker, prints the detected Node MAC and starts the service. The
Hub learns the MAC automatically on check-in, or you can set
`KYTKIN_NODE_MAC` in `/etc/kytkin/hub.env` with `sudoedit`.

To install a pinned release, add `--version v0.2.0` or download the script from
`releases/download/v0.2.0/install-hub.sh`.

On a checkout, the same scripts install local build output:

```sh
sudo scripts/install-hub.sh --listen-addr 0.0.0.0:8788
```

## Uninstall

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/uninstall-node.sh \
  | sudo bash
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/uninstall-hub.sh \
  | sudo bash
```

The Node script stops installed Compose projects and removes the Node unit,
binary, catalog, config, state, udev rules and `/etc/wolf`. The Hub script
removes the Hub unit, binary, web panel, catalog, config, state and service
user.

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

`Stream` and `LLM` are shipped as service packages and start disabled. Custom
services can be created with the visual editor and Store packages are
installed from the `services/` catalog. Host-specific work belongs in optional
`host/install`, `host/uninstall` and `host/activity` scripts inside the package.
See [docs/service-development.md](docs/service-development.md).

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
| `scripts/` | Install, uninstall, release and Moonlight pairing helpers |
| `docs/` | Setup, building, service development and networking guides |

## Development

Build and test instructions are in [docs/building.md](docs/building.md) and
[getting-started.md](docs/getting-started.md) covers day-to-day usage.
