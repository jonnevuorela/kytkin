# Contributing

Coding agents should also read [AGENTS.md](AGENTS.md) for the service package and live deployment workflow.

## Commits

- Use the imperative mood with a short subject line: `state: reject stale state versions`.
- Keep the subject under 72 characters. Put the reason for a change in the body
  when it is not obvious from the diff.
- No emoji, no marketing language, no generated attributions.
- One concern per commit.

Prefixes follow the common convention (`feat:`, `fix:`, `docs:`, `ci:`,
`refactor:`, `test:`, `chore:`).

## Releases

Releases are cut from tags. Push a tag such as `v0.2.0` to run the release
workflow. It builds all Hub, Node, web, catalog, deploy and Decky assets and
creates a GitHub release.

## Code

- Go: standard library first, keep packages small. The Hub owns state and the Node owns host I/O.
- TypeScript/React: strict mode, shared UI lives in `client/core`.
- Device or user specific values never belong in the repository. Use the
  environment variables documented in `.env.example` and example files.

## Checks

```sh
make test
make vet
```

Run `make build` before opening a pull request that touches the UI.
