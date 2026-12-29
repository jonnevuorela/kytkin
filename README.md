<p align="center"><img src="docs/logo.png" width="112" alt="Kytkin clutch logo"></p>

# Kytkin

**LAN power and services, one switch.**

Kytkin is a lightweight control plane for a Linux machine on your local network.
The **Hub** provides the web API and dashboard. The **Node** runs on the managed
machine and handles Wake-on-LAN, suspend, reboot, shutdown and Docker Compose
services.

Services such as Stream (Wolf) and LLM (Strata) are installed as service
packages. Each package ships its own Compose definition, metadata and optional
host hooks. Kytkin adds the Store, the visual Compose editor, health monitoring
and sleep inhibition around those packages.

Kytkin runs on ordinary IP networking. Use a LAN, WireGuard, Tailscale or
another private network. See [docs/networking.md](docs/networking.md).

## Install

Installers are downloaded from the latest GitHub release. They verify release
checksums, check dependencies first and roll back on failure.

### Hub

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

The Hub installer generates a random token, prints the Hub URL and token, and
prints a ready Node install command. Copy that command to the Node machine. The
general form is:

### Node

Run on the managed machine:

```sh
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-node.sh \
  | sudo bash -s -- --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>
```

Placeholder values in angle brackets are rejected. The Node installer validates
systemd and Docker, prints the detected Node MAC and starts the service. The
Hub learns the MAC automatically on check-in, or you can set `KYTKIN_NODE_MAC`
in `/etc/kytkin/hub.env` with `sudoedit`.

To install a pinned release, add `--version v0.2.0` or download the script from
`releases/download/v0.2.0/install-hub.sh`.

On a checkout, the same scripts install local build output:

```sh
sudo scripts/install-hub.sh --listen-addr 0.0.0.0:8788
```

## Clients

- **Web panel**: hosted by the Hub at the Hub URL. Open it in a desktop or mobile
  browser, or install it as a PWA.
- **Decky plugin**: optional client for Steam Deck Game Mode. Download
  `kytkin-decky-v<version>.zip` from the release and install it with Decky
  Loader. It provides power controls, service start/stop/restart, a Moonlight
  shortcut button, stream addresses and an in-plugin updater.
- **Desktop shell**: optional Electron client built from `client/desktop`.

## Updates

The Hub checks GitHub releases and shows an update banner in the web panel when a newer version is available. It shows copyable update commands for the Hub and Node and never installs updates automatically. Set `KYTKIN_UPDATE_CHECK=false` in `/etc/kytkin/hub.env` to disable the check.

The Decky plugin checks GitHub releases itself, downloads the matching ZIP and opens the Decky Loader install prompt to update the plugin in place.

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

`Stream` and `LLM` are shipped as service packages and start disabled. Stream
configures Wolf apps for Steam, Lutris, Heroic and the official Epic Games
Launcher AppImage with bundled artwork and a bar-less Sway layout, and mounts
the host `~/Games` directory into each launcher. The Stream card provides an
Epic login link flow and a Kill Wolf apps action for stuck sessions.
Custom services can be created with the visual editor and Store packages are
installed from the `services/` catalog. Host-specific work belongs in optional
`host/install`, `host/uninstall` and `host/activity` scripts inside the package.
See [docs/service-development.md](docs/service-development.md).

## Uninstall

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
