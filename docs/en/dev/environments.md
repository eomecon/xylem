# Two environments × two ways to run

xylem-gateway has only two data environments on this machine: **verify** and **stable**. Each has two ways to run:
the **local binary** (`make dev` / `make stable`, no docker) and **docker** (`make dev-docker` / `make stable-docker`).
Ports, data directories, compose project names and image tags are all kept apart, so a problem in one setup never pollutes the other.

One table to remember it all:

|              | Local binary (no image) | Docker (image) |
|--------------|------------------------|------------------|
| **Temporary verify** | `make dev`             | `make dev-docker` |
| **Stable**     | `make stable`          | `make stable-docker` |

| Target | How it runs | Port | Data directory | Image tag / project name |
|------|------|------|----------|-------------------|
| `make dev` | Local `./xylem serve`, rebuilds and restarts on `*.go` changes | gateway `10179` | `~/.xylem-verify` | — |
| `make dev-docker` | compose verify stack (gateway only) | gateway `10179` | `~/.xylem-verify` | `xylem-gateway:dev`, project `xylem-verify` |
| `make stable` | Local `./xylem serve` | gateway `10178` | `~/.xylem` | — |
| `make stable-docker` | compose stable stack (gateway only) | gateway `10178` | `~/.xylem` | `xylem-gateway:stable`, project `xylem-gateway` |

---

## Verify — daily coding, debugging, acceptance

### `make dev` (fastest, the daily default)

Builds, then runs locally; changing `*.go` rebuilds and restarts the process. Data goes to `~/.xylem-verify`, fully isolated from stable.

```bash
make dev
# dev: http://localhost:10179  data=~/.xylem-verify  (watching *.go — Ctrl-C to stop)
```

- Open `http://localhost:10179/ui/` (landing page) / `http://localhost:10179/ui/console/` (console)
- `Ctrl-C` stops it.
- The data directory is injected through `XYLEM_CONFIG_DIR=~/.xylem-verify` (`XYLEM_CONFIG_DIR` has the highest priority and always takes effect).

### `make dev-docker` (verify the containerized artifact)

Builds the `xylem-gateway:dev` image and starts the verify stack (gateway only, port `10179`, its own compose project `xylem-verify`).

```bash
make dev-docker
# VERIFY gateway   http://localhost:10179   (image xylem-gateway:dev)
```

Companions:

```bash
make dev-logs            # follow the verify stack logs
make dev-shell           # enter the verify stack container
make dev-docker-down     # stop it (volumes kept)
```

**Why it never "pulls an image"**: the image tag is fixed at `xylem-gateway:dev` and build and run use the same value, so compose always finds the image on this machine and never goes to a registry.

---

## Stable

### `make stable-docker` (the stable deployment, image only)

Builds the `xylem-gateway:stable` image and starts the stable stack (gateway only, port `10178`).
The project name is fixed at `xylem-gateway`, the same one the stable containers started from the main worktree use — running from a worktree will not start a new stack and collide on ports.

```bash
make stable-docker
# PROD gateway   http://localhost:10178   (image xylem-gateway:stable)
```

Companions:

```bash
make stable-logs         # follow the stable logs
make stable-shell        # enter the stable container
make stable-restart      # restart the process only, no image rebuild
make stable-docker-down  # stop it (volumes kept)
```

### `make stable` (run stable data locally, without containers)

Runs the local binary against stable data `~/.xylem` on port `10178`. Because `10178` is usually held by the stable container,
it checks the port first: if it is taken, it tells you to run `make stable-docker-down` first.

```bash
make stable
```

---

## Data isolation rules

- **Verify** always uses `~/.xylem-verify`, **stable** uses `~/.xylem`; the two directories never overlap.
- ⚠️ Never copy stable config, database or tokens into the verify directory.
- The verify stack's compose project name is `xylem-verify` (`-p` isolation) and stable's is `xylem-gateway`;
  the two sets of containers, networks and volumes stay independent and can run at the same time (`10179` and `10178` coexist).
- Images are built and used on this machine, **never pushed to a registry**.

---

## Common tool targets (unrelated to running)

```bash
make build      # compile ./app -> ./xylem
make check      # pre-commit gate (genroutes --check + build + vet + test)
make test       # unit tests
make e2e        # containerized end-to-end (mock upstream, run locally on demand)
make vuln       # govulncheck dependency scan (run locally on demand)
make snapshot   # cross-compile release packages into dist/
make help       # list every target
```
