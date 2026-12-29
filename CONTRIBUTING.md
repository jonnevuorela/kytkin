# Contributing

## Commits

- Use the imperative mood with a short subject line: `state: reject stale state versions`.
- Keep the subject under 72 characters. Put the reason for a change in the body
  when it is not obvious from the diff.
- No emoji, no marketing language, no generated attributions.
- One concern per commit.

Prefixes follow the common convention (`feat:`, `fix:`, `docs:`, `ci:`,
`refactor:`, `test:`, `chore:`). Release Please uses them to version the
components under `protocol/`, `servicespec/`, `wol/`, `hub/`, `node/`, `client/`,
`decky/` and `deploy/`.

## Code

- Go: standard library first, keep packages small; the Hub owns state and the Node owns host I/O.
- TypeScript/React: strict mode, shared UI lives in `client/core`.
- Device or user specific values never belong in the repository. Use the
  environment variables documented in `.env.example` and example files.

## Checks

```sh
make test
make vet
```

Run `make build` before opening a pull request that touches the UI.
