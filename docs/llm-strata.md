# Optional add-on: Strata / LLM mode

Streaming works without this document. Configure it only if you want Kytkin's
`LLM` mode and OpenAI-compatible `/v1` proxy in front of a local Strata server
on the gaming machine.

## Master

In `/etc/kytkin/master.env` set:

```sh
KYTKIN_UPSTREAM_URL=http://<gaming-machine>:8080
KYTKIN_UPSTREAM_TOKEN=            # optional bearer token for Strata
KYTKIN_LLM_WAIT_TIMEOUT=90s
```

Leave both empty for a streaming-only setup. Restart `kytkin-master` after
changing the file. The master strips browser `Origin`/`Referer` headers before
proxying to Strata and waits for the slave to reach `LLM` mode before sending
the upstream request. `DESKTOP_ACTIVE`, `MANUAL_HOLD` and `STREAM` return HTTP
409 instead of interrupting an active desktop/stream.

## Slave

In `/etc/kytkin/slave.env` set commands that start/stop Strata as a user service
or via `systemd-run --user`; for example:

```sh
KYTKIN_STRATA_URL=http://127.0.0.1:8080
KYTKIN_STRATA_START_CMD=systemctl --user start strata-headless.service
KYTKIN_STRATA_STOP_CMD=systemctl --user stop strata-headless.service
```

The slave runs as root, so user-systemd commands need `XDG_RUNTIME_DIR` /
`DBUS_SESSION_BUS_ADDRESS` for the target user or a system service instead. A
small wrapper under `/usr/local/sbin/kytkin-strata-start` that calls
`systemctl --user --machine=<user>@.host` or `runuser -u <user> -- ...` works.
The slave waits until `GET $KYTKIN_STRATA_URL/v1/models` returns HTTP 200.

Keep `/etc/kytkin/strata` or service files outside git; do not commit tokens or
host paths.

## Exposure

Clients talk to the master's `/v1` endpoint over Tailscale. Do not expose Strata
directly to the public internet. If the master itself proxies to a Tailscale
MagicDNS name, bind Strata to localhost or the tailnet interface and verify from
the server with:

```sh
curl -fsS http://<gaming-machine>:8080/v1/models
```

## Behavior and limits

- `/v1/*` requests on the master enter `LLM` mode automatically from `SLEEP`,
  `OFFLINE`, `DESKTOP_IDLE` or `ERROR`; in-flight requests are counted in
  `/api/v1/status` as `in_flight_llm`.
- Entering/leaving `LLM` uses the same desktop stop/start commands as `STREAM`.
- The PWA/Decky show the endpoint and in-flight count; they do not show Strata's
  model list.
- `KYTKIN_UPSTREAM_URL` is optional; without it the `/v1` proxy returns HTTP 503
  and streaming is unaffected.
