# Building a service package

A Kytkin service is a directory containing a Docker Compose file and optional
host integration scripts. Kytkin adds metadata, monitoring and sleep inhibition
on top of Compose. Compose itself remains the runtime format.

## Package layout

```text
services/my-service/
  compose.yaml
  .env.defaults        # optional defaults copied to .env on install
  icon.svg             # optional metadata icon
  host/install         # optional, runs as root before start/restart/save
  host/uninstall       # optional, runs as root during uninstall
  host/activity        # optional check for inhibit: activity
  README.md            # optional
```

## compose.yaml

Compose ignores top-level `x-` fields, so Kytkin metadata lives in the same
file:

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
    - command:docker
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

Metadata fields:

| Field | Meaning |
| --- | --- |
| `title`, `description`, `icon`, `version` | Shown on Store and service cards |
| `inputs` | Configurable values shown in metadata. Defaults also belong in `.env.defaults` |
| `requires` | Host prerequisites such as `command:docker` or `device:/dev/dri` |
| `inhibit` | `while-running` (default), `activity`, or `false` |
| `inhibitCheck` | Path relative to the package for the `activity` check. Defaults to `host/activity` |
| `endpoints` | Links shown on the service card. `url` is a link and `value` is copyable text |

Pin meaningful image tags where practical and avoid host-specific absolute
paths in the package. Put machine paths, ports and secrets in `.env` on the
Node. The web editor edits `compose.yaml` and `.env` as structured forms. Fields
it does not expose are preserved.

## Host hooks

Compose cannot manage udev rules, kernel modules or generated config files.
Those belong in `host/`:

- `host/install` runs as root with the service directory as working directory
  before start, restart and save (when the service is enabled). It also runs
  before auto-start after a reboot. It must be idempotent and fast enough for a
  service start. Values from `.env` are added to its environment, together with
  `KYTKIN_SERVICE_NAME` and `KYTKIN_SERVICE_DIR`.
- `host/uninstall` runs during uninstall for cleanup. Failures are ignored.
- `host/activity` is used by `inhibit: activity`. It exits 0 while the service
  is actively doing work. `stream` uses this to detect an active Wolf session
  container instead of treating the always-on Wolf server as active.

If a hook fails, the service card shows the error and the Node keeps retrying
on its normal reconcile interval.

## Store policy

The Store is the `services/` directory shipped with a Kytkin release. There is
no remote URL install and no marketplace service.

To add a package to the Store, open a pull request that:

1. adds `services/<name>/` with `compose.yaml` and optional files.
2. uses lowercase letters, digits, `-` or `_` for the name and service keys.
3. passes `docker compose config` with default values.
4. contains no secrets, tokens, personal paths or hostnames.
5. keeps host hooks small, readable and idempotent.

CI validates Compose parsing and metadata. Reviewers check host hooks because
services run with access to Docker and the host. Installing from the Store
copies the package to `/etc/kytkin/services/<name>/` and leaves it disabled.
