# Wolf Control

Self-hosted control plane for one Linux gaming machine and a homelab server.
It owns the power state and GPU mode of the gaming machine (`DESKTOP`, `STREAM`,
`LLM`, `SLEEP`), wakes it with Wake-on-LAN when needed, and streams
OpenAI-compatible requests to a local Strata instance.

Everything is Linux only. Nothing here assumes a specific hostname, user, IP
address or disk layout; device-specific values live in environment files.

## Components

| Path | Role | Release artifact |
| --- | --- | --- |
| `protocol/` | Shared Go wire types | Go module |
| `state/` | Deterministic presence state machine, no I/O | Go module |
| `wol/` | Wake-on-LAN magic packets | Go module |
| `master/` | Control plane API, SSE stream, OpenAI reverse proxy, mock mode | `wolf-master-linux-*` |
| `slave/` | Gaming machine agent: input monitor, inhibitors, transitions | `wolf-slave-linux-amd64` |
| `client/core` | React UI, API/SSE client, platform adapters, design tokens | part of client |
| `client/web` | Installable PWA served by the master | `wolf-web-v*.tar.gz` |
| `client/desktop` | Electron shell | `WolfControl-v*-x86_64.AppImage` |
| `decky/` | Thin Decky Loader plugin for Steam Deck Game Mode | `wolf-decky-v*.zip` |
| `deploy/` | Wolf compose file, systemd units, udev rules | `wolf-deploy-v*.tar.gz` |

## Architecture

```text
                       Tailnet
  browser / PWA  ─┐                 ┌─ /api/v1/*  ── state machine, SSE
  AppImage       ─┼── homelab-master┼─ /v1/*      ── Strata reverse proxy
  Decky plugin   ─┘                 └─ /internal/slave/checkin
                                              │
                                              │ 1 s check-in (bearer token)
                                              ▼
  Wake-on-LAN  ──────────────────────►  gaming-slave
  (UDP magic packet)                   ├─ /dev/input monitor (no grab)
                                       ├─ inhibitors: game, audio hook, LLM in flight
                                       ├─ desktop / Wolf / Strata transitions
                                       └─ Wolf (headless container) ◄── Moonlight
```

The master never exposes the gaming machine to the public internet. Clients
talk to the master over Tailscale; Moonlight connects directly to the Wolf
instance on the gaming machine. See `deploy/wolf/README.md`.

## States and safety

Presence values: `SLEEP`, `WAKING`, `DESKTOP_ACTIVE`, `DESKTOP_IDLE`, `STREAM`,
`LLM`, `GRACE_COUNTDOWN`, `MANUAL_HOLD`, `OFFLINE`, `ERROR`.

- **Primary actions** (`Start stream`, `Start LLM`, `Sleep`) send
  `override: "none"`. A busy desktop or an active session is rejected with
  HTTP 409 and an exact reason, for example
  `Desktop active · input 42 s ago · Steam running`.
- **Grace switch** shows a 25 second countdown. Moving the mouse or pressing a
  key on the machine, or pressing Cancel in the UI, cancels the switch and
  activates a 30 minute `MANUAL_HOLD` that blocks automatic and grace requests.
- **Hard override** is hidden under *Override and recovery* in the UI. It needs
  an explicit acknowledgement checkbox and a 2 second hold-to-confirm gesture.
- **State versions** are monotonic. The slave ignores responses older than the
  newest version it has applied. Versions start from the master's wall clock in
  milliseconds so a master restart cannot go backwards.
- **Idle classification** requires no recent input (±1 px mouse jitter is
  filtered) and no inhibitors. Optional automatic suspend is configured with
  `WOLF_AUTO_SLEEP`.
- **Unhappy paths** have first-class UI: master unreachable, auth error,
  offline slave, wake timeout (`ERROR`), conflict, manual hold and empty event
  log.

## Quick start with the built-in mock

The master has a simulated slave and a mock LLM upstream, so the whole client
can be developed without the gaming machine.

Requirements: Go 1.27+, Node 22+, pnpm 12+. The repository includes a
`.mise.toml` so `mise install` provisions the same versions.

```sh
mise install          # optional, if you use mise
make mock             # builds bin/ and runs master --mock on 127.0.0.1:8787
```

`make mock` uses `WOLF_TOKEN=dev` and a 20 second idle timeout. In another
terminal:

```sh
pnpm install
pnpm --filter @wolf-control/web dev   # http://localhost:5173
```

Enter `http://localhost:5173` as the master URL (Vite proxies `/api` and `/v1`
to the mock master) and `dev` as the token. You can also serve the production
build directly from the master:

```sh
make build-web
WOLF_TOKEN=dev WOLF_WEB_DIR=$PWD/client/web/dist ./bin/wolf-master --mock
```

Useful mock checks:

```sh
curl -H 'Authorization: Bearer dev' http://127.0.0.1:8787/api/v1/status
curl -N -H 'Authorization: Bearer dev' http://127.0.0.1:8787/api/v1/events
curl -H 'Content-Type: application/json' \
  -d '{"mode":"STREAM","override":"none","reason":"play"}' \
  http://127.0.0.1:8787/api/v1/mode
```

## Configuration

All settings are environment variables; `.env.example` documents every one.
Real environment files are gitignored. In deployment they live in
`/etc/wolf-control/`:

- `/etc/wolf-control/master.env` for the master
- `/etc/wolf-control/slave.env` for the slave
- `/etc/wolf-control/wolf.env` for the Wolf compose file

Important master variables: `WOLF_TOKEN`, `WOLF_LISTEN_ADDR`, `WOLF_SLAVE_MAC`,
`WOLF_WOL_TARGET`, `WOLF_UPSTREAM_URL`, `WOLF_UPSTREAM_TOKEN`, `WOLF_WEB_DIR`,
`WOLF_ROUTE_HINT`, and the policy timings (`WOLF_IDLE_TIMEOUT`,
`WOLF_GRACE_DURATION`, `WOLF_MANUAL_HOLD`, `WOLF_HEARTBEAT_TIMEOUT`,
`WOLF_WAKE_TIMEOUT`, `WOLF_LLM_WAIT_TIMEOUT`, `WOLF_AUTO_SLEEP`).

Important slave variables: `WOLF_MASTER_URL`, `WOLF_TOKEN`, `WOLF_STRATA_URL`,
transition commands (`WOLF_WOLF_UP_CMD`, `WOLF_WOLF_DOWN_CMD`,
`WOLF_STRATA_START_CMD`, `WOLF_STRATA_STOP_CMD`, `WOLF_DESKTOP_STOP_CMD`,
`WOLF_DESKTOP_START_CMD`, `WOLF_SUSPEND_CMD`, `WOLF_POWEROFF_CMD`) and the
inhibitor hooks (`WOLF_INHIBITOR_CMD`, `WOLF_GAME_PROCESSES`).

## API

All `/api/*` and `/internal/*` requests require
`Authorization: Bearer $WOLF_TOKEN`. `/v1/*` is the OpenAI-compatible proxy
and is meant to be reachable only on the private network.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/status` | Current snapshot |
| `GET` | `/api/v1/events` | SSE: `status`, `history`, `timeline`, keep-alives |
| `GET` | `/api/v1/timeline` | Event log (last 100 entries) |
| `POST` | `/api/v1/mode` | `{mode: STREAM\|LLM, override: none\|grace\|hard, reason}` |
| `POST` | `/api/v1/power` | `{action: suspend\|poweroff, override, reason}` |
| `POST` | `/api/v1/override/cancel` | Cancel a grace countdown, activate manual hold |
| `POST` | `/internal/slave/checkin` | Slave report, returns desired state and deadline |
| `ANY` | `/v1/*` | Reverse proxy to Strata with LLM state arbitration |

Proxy behavior: when the machine is in `SLEEP`, `OFFLINE`, `DESKTOP_IDLE` or
`ERROR`, the master requests `LLM` mode and waits for the slave (up to
`WOLF_LLM_WAIT_TIMEOUT`). `DESKTOP_ACTIVE`, `MANUAL_HOLD` and `STREAM` return
HTTP 409 and leave the active session untouched. Responses stream with
`FlushInterval: -1`; in-flight requests are counted in `in_flight_llm`.

## Deployment

### Homelab server (master)

```sh
sudo useradd --system --home /var/lib/wolf-control --shell /usr/sbin/nologin wolf-control
sudo install -m 0755 wolf-master /usr/local/bin/wolf-master
sudo install -d -m 0750 /etc/wolf-control
sudo install -m 0640 /dev/null /etc/wolf-control/master.env   # edit it
sudo install -m 0644 deploy/systemd/wolf-master.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now wolf-master
```

For the web client, unpack `wolf-web-v*.tar.gz` into `/usr/local/share/wolf-control/web`
and set `WOLF_WEB_DIR` to that directory. Bind the master to the Tailscale
address (or localhost behind a reverse proxy on the tailnet).

### Gaming machine (slave)

Prerequisites: Docker, the Wolf udev rules (see `deploy/wolf/README.md`),
`/dev/uinput` and `/dev/uhid`, and Wake-on-LAN enabled in BIOS and with
`ethtool -s <iface> wol g`.

```sh
sudo install -m 0755 wolf-slave /usr/local/bin/wolf-slave
sudo install -d -m 0750 /etc/wolf-control
sudo install -m 0640 /dev/null /etc/wolf-control/slave.env    # edit it
sudo install -m 0644 deploy/systemd/wolf-slave.service /etc/systemd/system/
sudo install -m 0644 deploy/udev/70-wolf-control.rules /etc/udev/rules.d/
sudo udevadm control --reload-rules && sudo udevadm trigger
sudo systemctl daemon-reload
sudo systemctl enable --now wolf-slave
```

The slave runs as root because it reads `/dev/input/event*` without grabbing
devices and invokes `loginctl`, `systemctl`, Docker and the configured
transition commands. A typical transition:

- `STREAM`: terminate the desktop session, `docker compose up -d` for Wolf,
  wait until `WOLF_WOLF_READY_ADDR` accepts TCP connections.
- `LLM`: terminate the desktop session, start Strata with
  `WOLF_STRATA_START_CMD`, wait until `GET $WOLF_STRATA_URL/v1/models` returns 200.
- `DESKTOP`: stop Wolf or Strata, optionally run `WOLF_DESKTOP_START_CMD`; the
  display manager is expected to bring the local session back.
- `SLEEP`: report `SLEEP` to the master first, then run `systemctl suspend` or
  `systemctl poweroff`. After resume the agent reports `DESKTOP`.

### LUKS and Wake-on-LAN

If the root filesystem is encrypted, the machine cannot finish booting after a
Wake-on-LAN until the volume is unlocked. On hardware with Secure Boot, TPM2
and `systemd-cryptenroll`, enroll a TPM2 key with PCR 7 and tell the boot chain
to use it (`tpm2-device=auto` in `/etc/crypttab` or `rd.luks.options`).
`scripts/tpm-enroll.sh` lists the LUKS devices and performs the enrollment with
`--apply`; it keeps the passphrase as fallback. Test a reboot before relying on
unattended wake. A hashed passphrase cannot unlock LUKS; the choices are a TPM
or keyfile, or entering the passphrase over a network unlock service.

### Releases

Every push to `main` is versioned per component by Release Please. Tags are
`<component>-v<version>`, for example `master-v1.0.0` and `client-v1.0.0`.
Download assets from the repository Releases page. Release assets:

| Target | Asset | Install |
| --- | --- | --- |
| Homelab server | `wolf-master-linux-amd64`, `wolf-master-linux-arm64` | Copy to `/usr/local/bin/wolf-master` |
| Gaming machine | `wolf-slave-linux-amd64` | Copy to `/usr/local/bin/wolf-slave` |
| Browser / phone | `wolf-web-v*.tar.gz` | Unpack into `WOLF_WEB_DIR` |
| Desktop and Steam Deck | `WolfControl-v*-x86_64.AppImage` | `chmod +x` and run; on Steam Deck add as a Non-Steam game if needed |
| Steam Deck Game Mode | `wolf-decky-v*.zip` | Decky Loader → enable Developer mode → install plugin from ZIP |
| Deployment files | `wolf-deploy-v*.tar.gz` | Contains `deploy/`, `scripts/`, `.env.example` |

Each target also uploads a `checksums-*.txt` file with SHA-256 sums.

For Decky, the Moonlight launch uses a Non-Steam shortcut: create a Non-Steam
game for Moonlight, note its AppID, then set `moonlight_appid` in
`config.json` inside the installed plugin folder (or set
`WOLF_MOONLIGHT_APPID` in the plugin environment). Without it the plugin still
controls the machine and shows the connection address.

## Development

```sh
make test          # Go tests, TypeScript type checks
make vet           # go vet for every Go module
make build         # Go binaries, PWA, Decky bundle
make build-desktop-ui
pnpm --filter @wolf-control/desktop build   # AppImage, requires Electron build deps
scripts/probe.sh > probe.txt                 # read-only machine inventory
```

Go workspace layout: `protocol/`, `state/`, `wol/`, `master/` and `slave/` are
separate modules tied together by `go.work`. Tests for the state machine cover
conflicts, grace countdowns, local and remote cancellation, manual hold, wake
with intent, heartbeat expiry, wake timeouts, local wake adoption and auto
sleep.

## License

MIT. See `LICENSE`.
