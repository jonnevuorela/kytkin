# Kytkin

Self-hosted control plane for one Linux gaming machine and a homelab server.
It owns the power state and GPU mode of the gaming machine (`DESKTOP`, `STREAM`,
`SLEEP`), wakes it with Wake-on-LAN when needed, and drives a headless Wolf +
Moonlight streaming session. An optional OpenAI-compatible proxy for a local
Strata instance is documented separately in [docs/llm-strata.md](docs/llm-strata.md).

Everything is Linux only. Nothing here assumes a specific hostname, user, IP
address or disk layout; device-specific values live in environment files.

New here? Follow [docs/getting-started.md](docs/getting-started.md) for the
streaming setup on Arch / CachyOS / Omarchy, [docs/troubleshooting.md](docs/troubleshooting.md)
when something fails, and [docs/distros.md](docs/distros.md) for distribution
details.

## Components

| Path | Role | Release artifact |
| --- | --- | --- |
| `protocol/` | Shared Go wire types | Go module |
| `state/` | Deterministic presence state machine, no I/O | Go module |
| `wol/` | Wake-on-LAN magic packets | Go module |
| `master/` | Control plane API, SSE stream, OpenAI reverse proxy, mock mode | `kytkin-master-linux-*` |
| `slave/` | Gaming machine agent: input monitor, inhibitors, transitions | `kytkin-slave-linux-amd64` |
| `client/core` | React UI, API/SSE client, platform adapters, design tokens | part of client |
| `client/web` | Installable PWA served by the master | `kytkin-web-v*.tar.gz` |
| `client/desktop` | Electron shell | `Kytkin-v*-x86_64.AppImage` |
| `decky/` | Thin Decky Loader plugin for Steam Deck Game Mode | `kytkin-decky-v*.zip` |
| `deploy/` | Wolf compose file, systemd units, udev rules | `kytkin-deploy-v*.tar.gz` |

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
instance on the gaming machine. `deploy/wolf` is the only part that configures Games on Whales' Wolf container; the control plane itself is independent of it.

## States and safety

Presence values: `SLEEP`, `WAKING`, `DESKTOP_ACTIVE`, `DESKTOP_IDLE`, `STREAM`,
`LLM`, `GRACE_COUNTDOWN`, `MANUAL_HOLD`, `OFFLINE`, `ERROR`.

- **Primary actions** (`Start stream`, `Sleep`, `Restart`, `Wake machine`) send
  `override: "none"`. A busy desktop or an active session is rejected with
  HTTP 409 and an exact reason, for example
  `Desktop active · input 42 s ago · Steam running`. Optional `Start LLM` only
  works when the Strata add-on is configured.
- **Grace switch** shows a short countdown (5 seconds by default, set with
  `KYTKIN_GRACE_DURATION`). Moving the mouse or pressing a key on the machine,
  or pressing Cancel in the UI, cancels the switch and activates a 30 minute
  `MANUAL_HOLD` that blocks automatic and grace requests. Starting the grace
  period takes one click; there is no extra confirmation dialog in between.
- **Return to desktop** is available while the machine is in `STREAM` or `LLM`
  (and while transitioning to either). On the gaming PC, hold `Esc` or gamepad
  `Select` for `KYTKIN_ESCAPE_HOLD` (default 3 s) to leave STREAM locally.
- **Failed transitions roll back**: if STREAM/LLM setup fails or is aborted,
  the slave restores the desktop and the master adopts `DESKTOP` instead of
  retrying the broken command forever.
- **Moonlight pairing** happens in desktop mode on `http://<gaming-pc>:47989/pin/#...`
  (from Wolf's logs), never on the paired-client HTTPS port 47984. See
  `scripts/wolf-pair.sh` and [docs/getting-started.md](docs/getting-started.md).
- **Hard override** is collapsed under *Override and recovery* in the UI. It
  needs an explicit acknowledgement checkbox and a 2 second hold-to-confirm
  gesture in the web client, or a destructive confirmation on the Deck.
- **State versions** are monotonic. The slave ignores responses older than the
  newest version it has applied. Versions start from the master's wall clock in
  milliseconds so a master restart cannot go backwards.
- **Idle classification** requires no recent input (±1 px mouse jitter is
  filtered) and no inhibitors. Optional automatic suspend is configured with
  `KYTKIN_AUTO_SLEEP`.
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

`make mock` uses `KYTKIN_TOKEN=dev` and a 20 second idle timeout. In another
terminal:

```sh
pnpm install
pnpm --filter @kytkin/web dev   # http://localhost:5173
```

Open http://localhost:5173 and enter `dev` as the token (Vite proxies `/api` and
`/v1` to the mock master). You can also serve the production
build directly from the master:

```sh
make build-web
KYTKIN_TOKEN=dev KYTKIN_WEB_DIR=$PWD/client/web/dist ./bin/kytkin-master --mock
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
`/etc/kytkin/`:

- `/etc/kytkin/master.env` for the master
- `/etc/kytkin/slave.env` for the slave
- `/etc/kytkin/wolf.env` for the Wolf compose file

Important master variables: `KYTKIN_TOKEN`, `KYTKIN_LISTEN_ADDR`, `KYTKIN_SLAVE_MAC`,
`KYTKIN_WOL_TARGET`, `KYTKIN_UPSTREAM_URL`, `KYTKIN_UPSTREAM_TOKEN`, `KYTKIN_WEB_DIR`,
`KYTKIN_ROUTE_HINT`, and the policy timings (`KYTKIN_IDLE_TIMEOUT`,
`KYTKIN_GRACE_DURATION`, `KYTKIN_MANUAL_HOLD`, `KYTKIN_HEARTBEAT_TIMEOUT`,
`KYTKIN_WAKE_TIMEOUT`, `KYTKIN_LLM_WAIT_TIMEOUT`, `KYTKIN_AUTO_SLEEP`).

Important slave variables: `KYTKIN_MASTER_URL`, `KYTKIN_TOKEN`, `KYTKIN_STRATA_URL`,
`KYTKIN_STREAM_READY_ADDR`, transition commands (`KYTKIN_STREAM_UP_CMD`,
`KYTKIN_STREAM_DOWN_CMD`, `KYTKIN_STRATA_START_CMD`, `KYTKIN_STRATA_STOP_CMD`,
`KYTKIN_DESKTOP_STOP_CMD`, `KYTKIN_DESKTOP_START_CMD`, `KYTKIN_SUSPEND_CMD`,
`KYTKIN_POWEROFF_CMD`, `KYTKIN_REBOOT_CMD`), the stream escape gesture
(`KYTKIN_ESCAPE_HOLD`, `KYTKIN_ESCAPE_KEYS`) and the inhibitor hooks
(`KYTKIN_INHIBITOR_CMD`, `KYTKIN_GAME_PROCESSES`).

## API

All `/api/*` and `/internal/*` requests require
`Authorization: Bearer $KYTKIN_TOKEN`. `/v1/*` is the OpenAI-compatible proxy
and is meant to be reachable only on the private network.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/status` | Current snapshot |
| `GET` | `/api/v1/events` | SSE: `status`, `history`, `timeline`, keep-alives |
| `GET` | `/api/v1/timeline` | Event log (last 100 entries) |
| `POST` | `/api/v1/mode` | `{mode: DESKTOP\|STREAM\|LLM, override: none\|grace\|hard, reason}` |
| `POST` | `/api/v1/power` | `{action: suspend\|poweroff\|reboot, override, reason}` |
| `POST` | `/api/v1/override/cancel` | Cancel a grace countdown, activate manual hold |
| `POST` | `/internal/slave/checkin` | Slave report, returns desired state and deadline |
| `ANY` | `/v1/*` | Reverse proxy to Strata with LLM state arbitration |

Proxy behavior: when the machine is in `SLEEP`, `OFFLINE`, `DESKTOP_IDLE` or
`ERROR`, the master requests `LLM` mode and waits for the slave (up to
`KYTKIN_LLM_WAIT_TIMEOUT`). `DESKTOP_ACTIVE`, `MANUAL_HOLD` and `STREAM` return
HTTP 409 and leave the active session untouched. Responses stream with
`FlushInterval: -1`; in-flight requests are counted in `in_flight_llm`.

## Deployment

The complete streaming setup is in [docs/getting-started.md](docs/getting-started.md).
The short version on Arch / CachyOS / Omarchy:

```sh
make build
# homelab server:
sudo scripts/install-master.sh --binary bin/kytkin-master --web-dir client/web/dist
sudo editor /etc/kytkin/master.env          # from deploy/env/master.env.example
sudo systemctl enable --now kytkin-master

# gaming PC:
sudo scripts/install-wolf.sh --greetd      # omit --greetd for GDM/SDDM/LightDM
sudo editor /etc/kytkin/wolf.env            # WOLF_STEAM_LIBRARY, WOLF_RENDER_NODE
sudo scripts/wolf-configure-steam.sh        # direct Steam Big Picture app
sudo scripts/wolf-pair.sh                   # pair Moonlight in desktop mode
sudo editor /etc/kytkin/slave.env           # from deploy/env/slave.env.example
sudo scripts/install-slave.sh --binary bin/kytkin-slave
sudo scripts/enable-wol.sh
sudo scripts/doctor.sh --all
```

Environment templates are in `deploy/env/` (`master.env.example`,
`slave.env.example`) and `deploy/wolf/wolf.env.example`. The unified annotated
`.env.example` remains for development reference. Legacy `KYTKIN_KYTKIN_*` and
`KYTKIN_WOLF_*` names are accepted as fallbacks for the STREAM settings;
canonical names are `KYTKIN_STREAM_READY_ADDR`, `KYTKIN_STREAM_UP_CMD` and
`KYTKIN_STREAM_DOWN_CMD`.

The slave runs as root because it reads `/dev/input/event*` without grabbing
devices and invokes `loginctl`, `systemctl`, Docker and the configured
transition commands. A typical transition:

- `STREAM`: terminate the desktop session, `docker compose up -d` for Wolf,
  wait until `KYTKIN_STREAM_READY_ADDR` accepts TCP connections. Hold `Esc`
  (or a configured key such as gamepad Select) for `KYTKIN_ESCAPE_HOLD`
  (default 3 seconds) on the machine to escape the stream and return to the
  desktop. The slave reports the escape to the master, which adopts `DESKTOP`.
- `DESKTOP`: stop Wolf (and optional Strata), optionally run
  `KYTKIN_DESKTOP_START_CMD`; the display manager is expected to bring the local
  session back.
- `SLEEP`: report `SLEEP` to the master first, then run `systemctl suspend`,
  `systemctl poweroff` or `systemctl reboot`. After resume or reboot the agent
  reports `DESKTOP` and the master adopts it.
- Optional `LLM`: see [docs/llm-strata.md](docs/llm-strata.md).

### Maintenance scripts

| Script | Purpose |
| --- | --- |
| `scripts/install-master.sh` | Install master binary, systemd unit, web and Decky store |
| `scripts/install-slave.sh` | Install slave binary atomically, systemd, udev, modules |
| `scripts/install-wolf.sh` | Install Wolf compose, env template, udev rules |
| `scripts/wolf-configure-steam.sh` | Add direct Sway Steam app (no bar) with shared Steam library/config |
| `scripts/wolf-pair.sh` | Start Wolf in desktop mode and print pairing URL |
| `scripts/enable-wol.sh` | Enable WoL and install persistent `kytkin-wol@.service` |
| `scripts/tpm-enroll.sh` | Enroll TPM2 token (PCR 7) for LUKS |
| `scripts/enable-tpm-unlock.sh` | Add TPM token plugin/libs to initramfs and rebuild |
| `scripts/doctor.sh` | Read-only PASS/WARN/FAIL diagnostics |
| `scripts/publish-decky-store.sh` | Build and publish Decky custom store files |

### LUKS and Wake-on-LAN

If the root filesystem is encrypted, a suspended machine wakes without disk
unlock, but a powered-off machine needs TPM2/keyfile or manual unlock before it
can finish booting after Wake-on-LAN. Enroll a TPM2 key with
`sudo scripts/tpm-enroll.sh --apply`, then run
`sudo scripts/enable-tpm-unlock.sh` to add the cryptsetup TPM2 token plugin and
TSS libraries to the initramfs and rebuild the boot image. The passphrase stays
as fallback. Test one reboot before relying on unattended wake.

### Releases

While pre-1.0, deploy from a checkout with the scripts above; do not create tags
or releases until the first working version is confirmed. The release workflow
(kept below for later use) versions components per Release Please; tags are
`<component>-v<version>`, for example `master-v0.2.0` and `client-v0.2.0`.
Release assets:

| Target | Asset | Install |
| --- | --- | --- |
| Homelab server | `kytkin-master-linux-amd64`, `kytkin-master-linux-arm64` | Copy to `/usr/local/bin/kytkin-master` |
| Gaming machine | `kytkin-slave-linux-amd64` | Copy to `/usr/local/bin/kytkin-slave` |
| Browser / phone | `kytkin-web-v*.tar.gz` | Unpack into `KYTKIN_WEB_DIR` |
| Desktop and Steam Deck | `Kytkin-v*-x86_64.AppImage` | `chmod +x` and run; on Steam Deck add as a Non-Steam game if needed |
| Steam Deck Game Mode | `kytkin-decky-v*.zip` | Decky Loader → enable Developer mode → install plugin from ZIP |
| Deployment files | `kytkin-deploy-v*.tar.gz` | Contains `deploy/`, `scripts/`, `.env.example` |

Each target also uploads a `checksums-*.txt` file with SHA-256 sums.

For Decky, the Moonlight launch uses a Non-Steam shortcut and automatically
detects the Moonlight shortcut AppID from Steam's `shortcuts.vdf` (picking the
most recently played Moonlight shortcut when several exist). `moonlight_appid`
in the plugin's `config.json` or `KYTKIN_MOONLIGHT_APPID` still overrides the
auto-detection. Without any Moonlight shortcut the plugin still controls the
machine and shows the connection address.

### Updating the Decky plugin

The master can host a minimal Decky custom store from `KYTKIN_DECKY_DIR`:

- store URL: `http://<master>:<port>/decky/plugins`
- versions endpoint: `http://<master>:<port>/decky/plugins/versions`
- artifact: `http://<master>:<port>/decky/kytkin-decky.zip`

Set that store URL once in Decky Loader settings (Store -> Custom). To publish
a new plugin build:

```sh
scripts/publish-decky-store.sh 0.1.4 http://<master>:<port>/decky/kytkin-decky.zip
sudo scripts/install-master.sh --decky-dir dist/decky-store --no-restart
```

`publish-decky-store.sh` rebuilds the Decky bundle before packaging so a stale
`decky/dist` is never shipped.

Decky Loader then shows the update for the installed Kytkin plugin. The plugin
version comes from the packaged `package.json`; bump it when publishing an
update.

The plugin also has a **Check for updates** row under Plugin. It queries GitHub
for the newest stable `decky-v*` release (default repository
`jonnevuorela/kytkin`, override with `KYTKIN_UPDATE_REPO` or `update_repo` in
the plugin's `config.json`), compares it with the installed `package.json`
version, and offers to download the release ZIP into `~/Downloads` or open the
release page in the Steam browser. No release is reported until a `decky-v*`
GitHub release is actually published.

## Development

```sh
make test          # Go tests, TypeScript type checks
make vet           # go vet for every Go module
make build         # Go binaries, PWA, Decky bundle
make build-desktop-ui
pnpm --filter @kytkin/desktop build   # AppImage, requires Electron build deps
scripts/probe.sh > probe.txt                 # read-only machine inventory
```

Go workspace layout: `protocol/`, `state/`, `wol/`, `master/` and `slave/` are
separate modules tied together by `go.work`. Tests for the state machine cover
conflicts, grace countdowns, local and remote cancellation, manual hold, wake
with intent, heartbeat expiry, wake timeouts, local wake adoption and auto
sleep.

## License

MIT. See `LICENSE`.
