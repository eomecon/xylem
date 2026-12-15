# Deployment

Both the production and the verify environment have exactly one deployment path: `make deploy`.
Defaults live in one place — `deploy/env/<env>.env`. Compose refuses to render without them, and startup
validates three hard rules; anything that fails makes the container exit instead of degrading silently.

## One manifest

| Key | prod (`deploy/env/prod.env`) | dev (`deploy/env/dev.env`) |
|---|---|---|
| `HOST_UID` / `HOST_GID` | `1001` / `1001` | `1001` / `1001` |
| `XYLEM_PORT` | `10178` | `10179` |
| `XYLEM_HOME` | `/data/xylem/prod` | `/data/xylem/dev` |
| `XYLEM_IMAGE` | `xylem-gateway:stable` | `xylem-gateway:dev` |
| `COMPOSE_PROJECT_NAME` | `xylem-gateway` | `xylem-verify` |

Changing machine, directory or uid means editing this table only. The Makefile's `dev` / `stable` /
`tui` / `status` targets read the same files for port and data directory.
`XYLEM_VERSION` and `XYLEM_GIT_SHA` are not in the manifest: `make deploy` derives them from git at
build time, writes them into container labels, and checks them against the running container.

First deployment on a machine — create the data directories (root, once):

```bash
make bootstrap-dirs
# equivalent to:
# sudo install -d -o 1001 -g 1001 /data/xylem/prod /data/xylem/dev
```

## `make deploy`

```bash
make deploy                 # reads deploy/env/prod.env, full flow
make deploy FRESH=1         # first install: no rollback on failure (same path)
make deploy SKIP_BUILD=1    # do not build; start the manifest tag as-is (troubleshooting)
ENV_FILE=deploy/env/dev.env make deploy   # same flow, verify environment
```

The flow is fixed:

1. read the manifest, derive version (`git describe`) and git sha;
2. preflight: the data directory exists and is owned by `HOST_UID`; whoever holds the port must belong to this environment's compose project;
3. `docker compose build`, tagged `xylem-gateway:<version>` and with the manifest tag;
4. `docker compose up -d`;
5. wait for `:PORT/health` (60 s at most; an exited container fails immediately);
6. check the three rules below;
7. success: record the image in `<XYLEM_HOME>/.last-good`, print version / sha / data directory / owner;
8. failure: re-`up -d` the image recorded in `.last-good`, explain why, exit non-zero. `.last-good` is written only on success.

`make stable-docker` / `make dev-docker` are retired names; they now run this same path (reading the
prod / dev manifest) so existing habits keep working.

## Three hard rules

Validated at startup; failure exits, never silently degrades.

1. **Owner**: the mounted data directory's owner must equal `HOST_UID`.
   `deploy/entrypoint.sh` stats the mount, prints both uids and the directory and exits on a mismatch;
   `make deploy` checks it before and after startup as well.
   The `chown … || true` is gone: a failing chown must stop the container rather than leave files owned by someone else.
2. **Ownership**: when the port is taken, the holder's compose project must equal this environment's
   `COMPOSE_PROJECT_NAME`; otherwise startup is refused and the holder is named. It never grabs a port
   from another project or a non-container process.
3. **Consistency**: the container's `xylem version` == the image tag's version segment == the
   `xylem.version` label; the `xylem.git-sha` label must also equal the HEAD it was built from.
   Any mismatch fails the deploy.

## Rollback

- On success `make deploy` writes `<XYLEM_HOME>/.last-good` with `image=`, `version=`, `sha=`, `port=`, `data=`, `at=`.
- Any failure (build, up, health, rules) automatically brings back the `.last-good` image, waits for health, and exits non-zero.
- A failure never pollutes `.last-good`: it is replaced atomically only after every check passes.
- `FRESH=1` skips automatic rollback for a first install; the path and the checks are unchanged.

## Retired entry points

| Entry point / default | Status | Replacement |
|---|---|---|
| Bare `docker compose up` | **Retired.** Without an env file compose reports missing `COMPOSE_PROJECT_NAME` / `HOST_UID`; there is no fallback default left | `make deploy` |
| `~/.xylem` as the production data directory | **Retired.** Production data lives in `/data/xylem/prod`, verify data in `/data/xylem/dev` | `XYLEM_HOME` in `deploy/env/*.env` |
| The `1000` default for `HOST_UID` / `HOST_GID` | **Retired.** Missing means failure, not files owned by someone else | `HOST_UID` / `HOST_GID` in `deploy/env/*.env` |
| `.env.example` / `.env` as a second set of defaults | **Retired** (files deleted) | `deploy/env/*.env` |
| `docker-compose.verify.yml` (empty overlay) | **Retired** (file deleted) | `--env-file deploy/env/dev.env` |
| `make stable-docker` / `make dev-docker` | Kept as old names; internally the same path as `make deploy` | `make deploy` |
| SurrealDB statistics projection | **Retired** (2.10.1). The gateway uses the file ledger only; re-enabling it means running a database separately and configuring it explicitly — there is no default endpoint and no `XYLEM_SURREAL_*` variable | file ledger (`stats.jsonl` / `cooldown.json`) |

`xylem gateway` and `xylem docker` still exist, but are positioned as **dev-machine only**: they start a
local gateway with the host uid and `XYLEM_HOME`/`XYLEM_PORT`, do not read `deploy/env/*.env`, and do not
run the port-ownership check a real deployment needs. `--help` and `docs/guide/cli.md` say so.
Production always deploys with `make deploy`.

## Two data roots

Client and server state are split by who owns them, and neither root reads the other's files:

| Root | Location | Owner | Files |
|---|---|---|---|
| client | `~/.xylem/tui` (`XYLEM_CLIENT_DIR` overrides) | the person running the CLI | `credentials.json`, `tui-gateway`, `agent.yaml`, `models.json` |
| server | `XYLEM_HOME` from the manifest (`XYLEM_SERVER_DIR` overrides) | `HOST_UID` | `config.json`, `stats.jsonl`, `cooldown.json`, `auth_tokens.json` |

- An unwritable client directory does not affect the server; with an unwritable server directory the CLI's read-only commands still work.
- While files are still in the old `~/.xylem` root, reads fall back there (read-only) and writes always go to the new location; startup prints one line saying to run `xylem migrate-data`.

### Cutover order

```bash
xylem migrate-data            # dry run: prints source → target → action, touches nothing
xylem migrate-data --apply    # move for real; existing targets are never overwritten, leftovers are only listed
make deploy                   # deploy (below)
```

The command is idempotent: a second run only reports the conflicts and leftovers that are still there.
Files such as `trajectory.jsonl` and `config.json.bak-*` are not moved; delete them once you have looked.

## Deployment trusts the image and the manifest only

**A deployment trusts the release image and the manifest; the compose file or code version lying in a
working directory does not take part.** The git sha in the report is the evidence: `make deploy` writes
the sha and version into container labels at build time and checks them after startup, so the printed
`git sha` / `image` / `env` describe what is actually running.

## Troubleshooting

```bash
make stable-logs                  # prod stack logs (entrypoint refusals show up here)
make stable-shell                 # enter the container
make stable-docker-down           # stop it (data kept)
docker compose --env-file deploy/env/prod.env config   # inspect the rendered result
```

- Port held by something else: `ss -ltn | grep :10178`, then `docker ps --filter publish=10178` to see the owner.
- Entrypoint reports a wrong owner: `sudo chown -R 1001:1001 /data/xylem/prod` (once; the container must not chown it).
- Version mismatch: the image was not built by this run. Re-run `make deploy` instead of hand-running `up`.
