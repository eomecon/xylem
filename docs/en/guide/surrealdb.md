# SurrealDB integration: getting started

The gateway's runtime state (request log, model cooldown, trajectory, fix knowledge) is projected into SurrealDB,
which brings structured queries, aggregation and live subscriptions. **On by default**
(`storage.surrealdb.enable: true`): when the database is unreachable, startup logs one warning and the gateway
falls back to the file ledgers (`stats.jsonl` / `trajectory.jsonl`) while it keeps serving; only when
`"enable": true` was written **explicitly** and authentication fails does startup error out (with the default-on
setting an auth failure also degrades, with just a warning). An explicit `false` means no database connection at
all, only the file ledgers. For the design trade-offs see
[docs/design/surrealdb-integration-design.md](../design/surrealdb-integration-design.md).

Two ways to start, one codebase:

| | A. docker-compose | B. Local |
|---|---|---|
| Who runs the database | the `surrealdb` service in compose | an instance you start on the host |
| Where the gateway runs | the `gateway` service in compose | the host binary (`xylem serve`) |
| endpoint | `ws://surrealdb:20202` | `ws://127.0.0.1:20202` |
| Best for | a clean machine, the whole stack in one command | an existing SurrealDB here, or no containers |

The port is fixed at **20202** because `127.0.0.1:8000` is taken by the SurrealDB this machine uses for its
knowledge base (`NS=ops DB=kb`) — each instance keeps its own port and they do not interfere.

## A. Start with docker-compose (recommended)

**One command**:

```bash
git clone https://github.com/eomecon/xylem.git   # or the same path on gitcode.com / gitee.com
cd xylem
make stable-docker
```

`make stable-docker` does the following:
- create `.env` from `.env.example` (if it does not exist)
- create the `config/` directory and `config.json` (with SurrealDB enabled)
- build the `xylem-gateway:stable` image and start the gateway + surrealdb containers

**Manual configuration** (optional):

Edit `.env` to set the SurrealDB credentials:

```bash
SURREAL_USER=root
SURREAL_PASS=change-me-to-a-strong-password
```

Edit `config/config.json` to adjust the configuration (SurrealDB is already enabled):

```json
{
  "storage": {
    "surrealdb": {
      "enable": true,
      "endpoint": "ws://surrealdb:20202",
      "namespace": "xylem",
      "database": "gateway"
    }
  }
}
```

**Verify**:

```bash
docker compose ps                     # both services should be healthy
curl -fsS http://127.0.0.1:20202/health
curl -fsS http://127.0.0.1:10178/health
```

**Common commands**:

```bash
make stable-logs    # tail the logs
make stable-docker-down    # stop the services
docker compose down -v   # stop and delete the data volumes
```

## Pointing the TUI at a remote gateway

With the gateway in a container (or on a remote machine), the TUI's default `127.0.0.1:10178` does not connect.
Two ways:

```bash
# A: state it explicitly
xylem tui --gateway http://<host>:10178

# B: plain xylem tui, which prompts when it cannot connect
xylem tui
# → the local gateway is not running, enter the remote gateway address
# → gateway: http://<host>:10178▌
```

## B. Local start

**1. Start the database** (skip if this machine already runs one; note that 20202 avoids the 8000 the knowledge
base uses)

```bash
export SURREAL_USER=root
export SURREAL_PASS=change-me-to-a-strong-password
surreal start --user "$SURREAL_USER" --pass "$SURREAL_PASS" \
  --bind 127.0.0.1:20202 surrealkv:~/.xylem/surreal.db

curl -fsS http://127.0.0.1:20202/health   # verify
```

**2. Turn on the config**

The `storage` section of `~/.xylem/config.json`:

```json
{
  "storage": {
    "surrealdb": {
      "enable": true,
      "endpoint": "ws://127.0.0.1:20202",
      "namespace": "xylem",
      "database": "gateway"
    }
  }
}
```

**3. Credentials go in environment variables, not the config file**

```bash
export XYLEM_SURREAL_USER=root
export XYLEM_SURREAL_PASS=change-me-to-a-strong-password
```

For an unauthenticated instance (`surreal start --unauthenticated`) leave both variables empty; empty credentials
are valid.

**4. Start the gateway and verify**

```bash
xylem serve
curl -fsS http://127.0.0.1:10178/health
```

`[xylem] surrealdb store: pump started` in the gateway log means the projection is running;
`surrealdb store unavailable, falling back to file ledger` means the database is unreachable and the gateway has
fallen back to the file ledger (it keeps working and does not exit).

## Config fields

`storage.surrealdb` in `~/.xylem/config.json`:

| Field | Default | Meaning |
|---|---|---|
| `enable` | `true` | Master switch. On by default; when the database is unreachable it degrades to the file ledger, and `false` means no database connection at all |
| `endpoint` | `ws://127.0.0.1:20202` | WebSocket address. Inside compose it is `ws://surrealdb:20202` |
| `namespace` | `xylem` | SurrealDB namespace |
| `database` | `gateway` | SurrealDB database |
| `allow_raw_sql` | `false` | Whether `/api/stats/query` accepts raw SurrealQL. Only recommended while listening on loopback |
| `batch_size` | `200` | Rows projected per pump batch |
| `flush_interval_ms` | `1000` | Pump flush interval |
| `retention_days` | `14` | History retention in days; expired rows are swept (a scheduled `DELETE`, not native TTL) |
| `sweep_interval_ms` | `3600000` | Sweep interval |

Environment variables (never in the config file, see "Authentication" below):

| Variable | Meaning |
|---|---|
| `XYLEM_SURREAL_ENDPOINT` | overrides the configured `endpoint` (used by the compose setup) |
| `XYLEM_SURREAL_USER` / `XYLEM_SURREAL_PASS` | credentials. **Read only outside the config file**, so `GET /api/config` cannot leak them |

## Authentication rules

```text
XYLEM_SURREAL_USER / XYLEM_SURREAL_PASS (environment variables)
        ↓ neither is set
anonymous connection (valid for an unauthenticated instance)
        ↓ the server rejects it
startup fails and asks you to set the environment variables
```

- **Only an explicit `"enable": true` plus an auth failure exits**; a connection failure does not (it falls back to the file ledger and keeps serving); with the default-on setting an auth failure also degrades, with just a warning.
- An endpoint pointing off loopback with no credentials logs one warning at startup (not blocking — the network may be trusted).
- The password never enters `config.json` — that file gets backed up, returned by `GET /api/config` and pasted into issues.

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| Startup reports `surrealdb auth failed` | credentials missing or wrong | set `XYLEM_SURREAL_USER/PASS`; for an unauthenticated instance delete both variables |
| The log shows `falling back to file ledger` | the database is unreachable (normal degradation with the default) | check `curl http://127.0.0.1:20202/health`; the gateway is serving in degraded mode and the pump reconnects once the DB is back |
| Port conflict | another process already holds 20202 | `lsof -i :20202` to find it; or change the `endpoint` in the config and the database's `--bind` |
| History queries return 404 | `enable: false` | `/api/stats/history` is only registered when enabled |
| Want to run raw SurrealQL | the injection surface is off by default | set `allow_raw_sql: true`, confirm it listens on `127.0.0.1` only, then use `/api/stats/query` |
