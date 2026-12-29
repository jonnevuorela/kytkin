# Building from source

Requirements: Go 1.27+, Node 22+ and pnpm 12+.

```sh
make build
```

`make build` checks for Go, Node and pnpm before starting and runs
`pnpm install --frozen-lockfile`. It writes:

- `bin/kytkin-hub`
- `bin/kytkin-node`
- `client/web/dist`
- `decky/dist`

Useful targets:

```sh
make build-go        # Go binaries only, no Node or pnpm needed
make build-web       # web panel and workspace dependencies
make build-decky     # Decky plugin bundle
make mock            # Hub without a Node on 127.0.0.1:8788
make test            # Go tests and TypeScript typecheck
```

Local checkout install:

```sh
sudo scripts/install-hub.sh --listen-addr 0.0.0.0:8788
sudo scripts/install-node.sh --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>
```

From a checkout, the installers use local build output when it exists. The
curl installation method uses GitHub release assets instead.

Build release assets locally:

```sh
scripts/build-release.sh 0.2.0 out
```

Create a GitHub release from a tag:

```sh
git tag v0.2.0
git push origin v0.2.0
```

The release workflow builds and uploads all assets for the tag.
