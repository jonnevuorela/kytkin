# Agent guide for Kytkin

This file is for coding agents working in this repository. Read it before changing code, adding a service package or testing against a live Kytkin deployment.

## Ground rules

- Kytkin is Linux only and published under the MIT license.
- Never commit a real hostname, IP address, MAC address, username, absolute home path, access token or other secret.
- Keep user-facing docs in concise, informative English. Do not use em dashes, en dashes or semicolons in documentation prose or UI copy.
- Keep code consistent with the surrounding Go, TypeScript, React and shell patterns.
- One concern per commit. Do not add generated attribution or marketing language.
- Update docs when behavior, configuration or operator steps change.

## Repository map

| Path | Responsibility |
| --- | --- |
| `protocol/` | Wire types shared by Hub, Node and clients |
| `servicespec/` | Reads and validates service package metadata and Compose files |
| `hub/` | Hub HTTP API, SSE stream, Store catalog, web panel server, mock Node |
| `node/` | Host power commands, Compose reconciler, service hooks, sleep inhibition |
| `client/core/` | Shared React UI and API client |
| `client/web/` | Browser panel served by the Hub |
| `client/desktop/` | Electron wrapper |
| `decky/` | Optional Steam Deck Decky Loader plugin |
| `services/` | Shipped Store packages such as `stream`, `llm` and `example` |
| `deploy/` | systemd unit files and environment templates |
| `scripts/` | Installers, release builder and helper scripts |
| `docs/` | Setup, building, networking and service package guides |

The Hub owns desired state and command queues. The Node owns host I/O and executes Docker Compose and `host/` scripts. Clients talk only to the Hub.

## Baseline checks

Run these before considering a change complete:

```sh
make test
make vet
```

For UI changes also run:

```sh
make build
```

For a service package also validate its Compose file against defaults:

```sh
docker compose -f services/<name>/compose.yaml \
  --env-file services/<name>/.env.defaults config
```

## Creating a service package

A service package is a directory under `services/<name>/`. Use lowercase letters, digits, `-` or `_` for the name. The directory is copied to `/etc/kytkin/services/<name>/` on the Node when installed from the Store. New services arrive disabled.

Minimal layout:

```text
services/my-service/
  compose.yaml
  .env.defaults        # optional, copied to .env on first start
  icon.svg             # optional, referenced by x-kytkin.icon
  host/install         # optional, runs as root before start, restart, save and auto-start
  host/uninstall       # optional, runs during uninstall
  host/activity        # optional, used when inhibit: activity
  README.md            # optional
```

### compose.yaml metadata

Compose ignores top-level `x-` keys. Put Kytkin metadata in `x-kytkin` in the same file:

```yaml
x-kytkin:
  apiVersion: kytkin/v1
  title: My service
  description: One sentence about what it does
  icon: icon.svg
  version: 0.1.0
  inhibit: while-running
  inputs:
    - key: APP_PORT
      label: Host port
      default: "8080"
  requires:
    - command: docker
  endpoints:
    - label: Web UI
      url: http://192.168.1.20:8080

services:
  app:
    image: example/app:1.2.3
    restart: unless-stopped
    ports:
      - "${APP_PORT:-8080}:8080"
```

Metadata rules:

- `title`, `description`, `icon` and `version` are shown in the Store and on service cards.
- `inputs` drive the metadata form in the web editor. Every input must have a matching default in `.env.defaults` when a default makes sense.
- `requires` supports `command:<binary>` and `device:<path>`.
- `inhibit` is `while-running` by default. Use `activity` only when the service is normally idle and `inhibitCheck` can tell when it is active. Use `false` when the service must never block sleep.
- `endpoints` are links or copyable values on the service card.
- Keep image tags pinned where practical. Avoid host-specific absolute paths, IPs, ports, usernames and secrets in the package. Put those in `.env.defaults` or the Node's `.env`.

### Host hooks

Use `host/` for work Compose cannot express: udev rules, kernel modules, generated config files, host directories and device setup.

- `host/install`
  - Runs as root with the service directory as working directory.
  - Runs before start, restart and save when the service is enabled, and before automatic start after a reboot.
  - Receives every `.env` value in its environment plus `KYTKIN_SERVICE_NAME` and `KYTKIN_SERVICE_DIR`.
  - Must be idempotent and reasonably fast. A failure is shown on the service card and retried by the reconcile loop.
- `host/uninstall`
  - Runs as root during uninstall. Clean up generated files and containers. Failures are ignored by the Node.
- `host/activity`
  - Used by `inhibit: activity`. Exit 0 while the service is actively doing work, non-zero when idle.
  - Example: `stream` uses this to detect an active Wolf session instead of treating the always-on Wolf server as active.

Host hooks run with Docker and host privileges. Keep them small, readable and explicit. Never interpolate untrusted values directly into a shell command.

### Store policy

The Store is the `services/` directory shipped in a Kytkin release. There is no remote package URL install.

When adding a package:

1. Add `services/<name>/compose.yaml` and any optional files.
2. Ensure `docker compose config` passes with the defaults.
3. Add it to `README.md` if it is a shipped first-party package.
4. Keep host hooks idempotent and free of personal paths.
5. Do not add secrets or machine-specific configuration.

## Hooking a service into Kytkin core

Most services need only the package files. Add core code only when the service needs behavior that Compose metadata and host hooks cannot provide.

Where each layer lives:

- `protocol/`: API and command wire types. Extend existing structs in a backwards-compatible way or add a typed request/response.
- `node/`: host behavior. Service lifecycle is in `node/services.go`. Service-specific behavior such as Stream helpers lives in `node/stream.go`. `executeCommand` in `node/node.go` dispatches Hub commands.
- `hub/`: authenticated HTTP routes in `hub/server.go`. Add matching mock behavior in `hub/mock.go` so mock mode stays usable. Keep secrets out of timeline events and logs.
- `client/core/`: shared UI and `ApiClient`. Service cards and actions are in `client/core/src/App.tsx`, API methods in `client/core/src/api.ts`, types in `client/core/src/types.ts`.
- `client/web/`: only the build entry point and PWA shell. Rebuild this when `client/core` changes.
- `decky/`: independent Decky plugin UI. Mirror useful service actions if the Decky client needs them. Keep navigation vertical and D-pad friendly with no parallel service buttons.
- `services/<name>/`: package data and host hooks. Prefer putting host-specific setup here rather than in the Node.

Rules for service-specific core code:

- Prefer generic metadata, endpoints, hooks or Compose fields first.
- If a package needs a custom action, define a clear command type and validate all input in the Node.
- Never log tokens, auth callback URLs, `code`/`state` values or other one-time credentials.
- Add unit tests for pure parsers and generated config when practical.
- Update the in-panel docs in `client/core/src/Docs.tsx` and `docs/getting-started.md` when user-facing behavior changes.
- Bump the package `version` in `services/<name>/compose.yaml` for shipped package changes.
- Hub, Node, web and Decky versions come from release tags. Do not add a separate version constant.

Use `services/stream` as the reference for a complex package: generated Wolf config, host install, custom login actions, artwork, Sway mounts and cleanup. Still prefer simpler package-only solutions when possible.

## Live deployment discovery

Before testing a change against a running system, find out where Kytkin is actually running. Do not assume the Hub is `127.0.0.1:8788` or that the checkout is the deployed copy.

On a managed Node machine, inspect `/etc/kytkin/node.env` for:

- `KYTKIN_HUB_URL`
- `KYTKIN_TOKEN`
- `KYTKIN_SERVICES_DIR` (default `/etc/kytkin/services`)
- `KYTKIN_CATALOG_DIR` (default `/usr/local/share/kytkin/catalog`)
- `KYTKIN_STATE_DIR` (default `/var/lib/kytkin`)

On a Hub machine, inspect `/etc/kytkin/hub.env` for:

- `KYTKIN_LISTEN_ADDR`
- `KYTKIN_WEB_DIR`
- `KYTKIN_CATALOG_DIR`
- `KYTKIN_STATE_DIR`

Other discovery steps:

```sh
systemctl cat kytkin-hub.service kytkin-node.service
systemctl is-active kytkin-hub kytkin-node
ss -ltnp | grep 8788 || true
tailscale status || true
```

Use the discovered Hub URL with the token for API checks. Read the token into a shell variable and never print it in output, commits or replies:

```sh
curl -fsS "$HUB_URL/healthz"
curl -fsS -H "Authorization: Bearer $TOKEN" "$HUB_URL/api/v1/status"
```

If the Hub runs on another machine you can reach it over SSH or Tailscale only when that access already works. If authentication, host keys or permissions block access, stop and ask the user. Do not invent credentials, disable auth or guess hostnames.

## Deploying a change for live testing

The checkout is not the live installation. A change is only live when the deployed files and running processes have been updated.

Typical targets:

- Hub binary: `/usr/local/bin/kytkin-hub`
- Hub web assets: `/usr/local/share/kytkin/web`
- Hub and Node catalog: `/usr/local/share/kytkin/catalog/<name>`
- Node binary: `/usr/local/bin/kytkin-node`
- Installed services: `/etc/kytkin/services/<name>`

Steps:

1. Build the changed components. Use `make build` for Go binaries, web and Decky when needed.
2. Update the actual Hub and Node paths discovered above. Preserve existing service `.env` files when syncing package files.
3. Restart the affected systemd units.
4. Verify versions, service states and the changed behavior with `/api/v1/status` and, for UI changes, the built web assets served by the Hub.
5. Check service logs with Docker Compose and systemd when behavior differs.

Live deployment cautions:

- The Node copies new Store packages from the catalog into `/etc/kytkin/services/<name>` only when installing. Updating the catalog alone does not update an already installed package.
- The Node runs `host/install` before starting or restarting a service. Re-run it through a service restart or directly when testing package changes.
- Many services cache generated config at process start. For example Wolf reads `/etc/wolf/cfg/config.toml` only when the Wolf server starts, so after changing its config generator you must restart the Wolf/Stream service, not only re-run the generator.
- Restarting a service can interrupt an active user stream or game. Warn the user when that matters.
- Do not leave temporary containers, test sessions or generated files behind.
- Never copy live `.env` files or certificates into the repository.

## Testing checklist

For a package-only change:

1. Validate Compose with defaults.
2. Run `make test` and `make vet`.
3. Install or sync the package to the live Node and Hub catalog.
4. Verify it appears in `/api/v1/store` and installs disabled.
5. Start it through the Hub API or panel, check status and logs, then stop it.
6. Check host hook idempotency by running start twice.
7. Verify `inhibit` behavior and endpoints.
8. Confirm uninstall removes generated host artifacts.

For core or UI changes:

1. Run Go tests, typechecks and `make build`.
2. Deploy the rebuilt Hub, Node and web assets to the discovered live locations.
3. Test the affected API flow with the real Node or mock Hub.
4. Reload the web panel and check the service card or Store flow.
5. If Decky behavior changed, update the plugin build and test or clearly state it remains on the previous release.

If live access is unavailable or a destructive test is needed, explain what is blocked and ask the user before proceeding.
