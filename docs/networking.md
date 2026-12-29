# Networking

Kytkin uses ordinary IP networking. Run it on a LAN, WireGuard, Tailscale or
another private network you already use.

## Connections

- **Clients to Hub**: browser, desktop client and Decky plugin talk to the Hub
  URL and send `Authorization: Bearer <token>`.
- **Node to Hub**: the Node polls `KYTKIN_HUB_URL/internal/node/checkin`
  outbound. The managed machine needs no inbound port for Kytkin itself.
- **Streaming**: Moonlight connects directly to the managed machine on Wolf's
  ports. This traffic does not pass through the Hub. The Stream service card
  shows the Node's LAN and Tailscale addresses for Moonlight and the Wolf
  pairing URL when it is available.

## Hub listen address

`KYTKIN_LISTEN_ADDR` on the Hub chooses the bind address. The default is
`127.0.0.1:8788` (loopback). The installer accepts `--listen-addr`:

- `127.0.0.1:8788` behind an HTTPS reverse proxy or Tailscale Serve.
- `0.0.0.0:8788` on a trusted LAN.
- a private VPN or Tailscale address if you only want that interface
  (`tailscale ip -4`).

The bearer token protects the API. For any exposure beyond a trusted LAN, put
the Hub behind TLS (reverse proxy or VPN) and use a long random token.

## Node URL and private networks

`KYTKIN_HUB_URL` is just an HTTP(S) URL. It works over LAN, WireGuard, Tailscale
or another private network. Tailscale is a convenient option when the Hub and
Node are on different networks. Use the Hub's private address or DNS name in
`KYTKIN_HUB_URL` and open the same URL in the browser.

Do not hardcode public IPs or overlay addresses in the repository or service
packages. Keep them in `/etc/kytkin/hub.env` and `/etc/kytkin/node.env`.

## Service ports

Each service chooses its own Compose port mappings and network mode. `stream`
uses `network_mode: host` because Moonlight and Wolf need direct LAN/Tailscale
UDP/TCP ports. `llm` and custom services bind only the host ports listed in
their Compose file.
