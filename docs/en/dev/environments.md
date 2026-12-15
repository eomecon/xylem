# Two environments × two ways to run

xylem-gateway has only two data environments on this machine: **dev** and **prod**. Each has two ways to run:
the **local binary** (`make dev` / `make stable`, no docker) and **docker** (`make deploy` / `make dev-docker`).
Ports, data directories, compose project names and image tags live in one place — `deploy/env/prod.env` and
`deploy/env/dev.env` — and both the Makefile and compose read them there. The deployment flow itself is in
[`deploy.md`](deploy.md).

One table to remember it all (the numbers are the manifest values):

|              | Local binary (no image) | Docker (image) |
|--------------|-------------------------|----------------|
| **dev**      | `make dev`              | `ENV_FILE=deploy/env/dev.env make deploy` (old name `make dev-docker`) |
| **prod**     | `make stable`           | `make deploy` (old name `make stable-docker`) |

| Target | How it runs | Port | Data directory | Image tag / project name |
|------|------|------|----------|-------------------|
| `make dev` | Local `./xylem serve`, rebuilds and restarts on `*.go` changes | gateway `10179` | `/data/xylem/dev` | — |
| `make dev-docker` | compose dev stack (same path as `make deploy`) | gateway `10179` | `/data/xylem/dev` | `xylem-gateway:dev`, project `xylem-verify` |
| `make stable` | Local `./xylem serve` | gateway `10178` | `/data/xylem/prod` | — |
| `make deploy` | compose prod stack (same path as `make stable-docker`) | gateway `10178` | `/data/xylem/prod` | `xylem-gateway:stable`, project `xylem-gateway` |

First time on a machine, create the directories (root, once): `make bootstrap-dirs`.

---

## dev — daily coding, debugging, acceptance

### `make dev` (fastest, the daily default)

Builds, then runs locally; changing `*.go` rebuilds and restarts the process. Port and data directory come
from `deploy/env/dev.env`.

```bash
make dev
# dev: http://localhost:10179  data=/data/xylem/dev  (watching *.go — Ctrl-C to stop)
```

- Open `http://localhost:10179/ui/` (landing page) / `http://localhost:10179/ui/console/` (console)
- `Ctrl-C` stops it.
- The data directory is injected as `XYLEM_HOME=/data/xylem/dev` (`XYLEM_CONFIG_DIR` still wins when set).
- `make tui` / `make status` use the same data directory.

### `make dev-docker` (verify the containerized artifact)

Builds the `xylem-gateway:dev` image and starts the dev stack (port `10179`, its own compose project
`xylem-verify`). It runs the same path as `make deploy` (`ENV_FILE=deploy/env/dev.env make deploy`), checks
the same three rules and records `/data/xylem/dev/.last-good`.

```bash
make dev-docker
# or: ENV_FILE=deploy/env/dev.env make deploy
```

Companions:

```bash
make dev-logs            # follow the dev stack logs
make dev-shell           # enter the dev stack container
make dev-docker-down     # stop it (data kept)
```

---

## prod

### `make deploy` (the only production entry point)

Reads `deploy/env/prod.env`, builds and starts the prod stack (port `10178`, project `xylem-gateway`),
waits for health, checks the three rules, records `.last-good` on success and rolls back on failure.
The full flow, rollback and the retired-entry table are in [`deploy.md`](deploy.md).

```bash
make deploy
```

Companions:

```bash
make stable-logs         # follow the prod logs
make stable-shell        # enter the prod container
make stable-restart      # restart the process only, no image rebuild
make stable-docker-down  # stop it (data kept)
```

### `make stable` (run prod data locally, without containers)

Runs the local binary against `/data/xylem/prod` on port `10178`. Because `10178` is usually held by the
prod container, it checks the port first: if it is taken, it tells you to run `make stable-docker-down`.

```bash
make stable
```

---

## Data isolation rules

- **dev** uses `/data/xylem/dev`, **prod** uses `/data/xylem/prod`; the two never overlap and neither lives in anyone's home directory.
- Those two directories are the **server root** only (`config.json`, `stats.jsonl`, `cooldown.json`, `auth_tokens.json`).
  Client files (`credentials.json`, `tui-gateway`, `agent.yaml`, `models.json`) live in `~/.xylem/tui`;
  see [`deploy.md`](deploy.md) "Two data roots".
- ⚠️ Never copy prod config, database or tokens into the dev directory.
- The dev stack's compose project name is `xylem-verify`, prod's is `xylem-gateway`; the two sets of
  containers and networks stay independent and can run at the same time (`10179` and `10178` coexist).
- The data directory must be owned by the manifest's `HOST_UID` (`1001`); the container checks this before
  starting and exits on a mismatch.
- Images are built and used on this machine, **never pushed to a registry**.

---

## Common tool targets (unrelated to running)

```bash
make build           # compile ./app -> ./xylem
make check           # pre-commit gate (genroutes --check + build + vet + test)
make test            # unit tests
make bootstrap-dirs  # create /data/xylem/{prod,dev} owned by the manifest HOST_UID
make e2e             # containerized end-to-end (mock upstream, run locally on demand)
make vuln            # govulncheck dependency scan (run locally on demand)
make snapshot        # cross-compile release packages into dist/
make help            # list every target
```
