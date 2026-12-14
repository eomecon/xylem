# Development design: SurrealDB integration

PRD: [surrealdb-integration.md](surrealdb-integration.md)
Status: design pending (`needs-design`)

## First, a decision that departs from the PRD

The PRD says "move storage from JSON files to SurrealDB, falling back to files when the database is
unavailable". Written that way, the fallback path has two write branches (database and file), and a
switch in the middle loses a stretch of data: the database goes down and writes land in the file;
when the database recovers, that stretch sits in the file but not in the database. Neither side is
complete, and the merge logic is yours to write.

**Switch to WAL-first: the file stays the only source of truth, and SurrealDB is a queryable
projection of it.**

```text
Write path (unchanged)                    Projection path (new)
RecordRequest                             pump goroutine
   ↓                                         ↓
in-memory counters (unchanged)            read file delta → upsert into SurrealDB
   ↓                                         ↓
stats.jsonl (unchanged)  ←── watermark ───→  watermark file
```

Three consequences, all of them good:

1. **Zero change to the existing write path.** `appendStat` keeps every line it has, so regression
   risk is close to zero.
2. **Degradation comes for free.** When the database is down the pump sits there retrying and the
   ledger keeps writing. There is no "switch" action, so there is no window where switching loses
   data either.
3. **The migration tool shrinks to "set the watermark to 0".** No separate import logic: the pump
   pushes the whole history once.

The cost is projection lag (the pump pushes in batches, on the order of a second), so the database is
no real-time source of truth. That is enough for "the console refreshes live" and not enough for
"routing decisions" — but routing decisions should read memory anyway, see below.

## Why queries do not move into the database either

`GET /api/stats` is the endpoint the console polls on every refresh, and today it reads in-memory
counters (`IntentStat` / `bySource` / `byClient` / `byProvider` / `byModel` plus the `statsRecent`
ring buffer), with a sub-millisecond p50. **This one cannot become SQL**, or every console refresh
would fire a database aggregation.

So the split is fixed:

| Purpose | Data source | Why |
|---|---|---|
| `/api/stats` snapshot | in-memory counters (unchanged) | high frequency, sub-millisecond |
| `/api/stats/history` history queries | SurrealDB | low frequency, needs filtering/aggregation |
| Routing decisions (pick a model, check cooldown) | in-memory map (unchanged) | runs on every request, must not hit the database |
| Cold-start recovery | files (unchanged) → then sync into the database | existing logic |

In one line: **the database only carries "history that does not fit in memory" and "aggregation that
memory cannot compute"**, and never enters the hot path.

## Package layout

```text
internal/store/
├── store.go        # Sink interface, Config, Open()
├── wal.go          # watermark read/write + pump loop + graceful shutdown
├── surrealdb.go    # SDK client, batch upsert, queries
├── schema.go       # DEFINE TABLE / DEFINE INDEX statement constants
├── cooldown.go     # full reconciliation of cooldown state (see section 5)
├── history.go      # structured history queries (/api/stats/history)
└── surrealdb_integration_test.go  # build tag: surrealdb
```

It does not go into `internal/core`: `core` is the routing domain, and adding a network dependency
there would force every unit test to connect to a database. `store` depends on `core` one way (using
only the `core.RequestLog` type); the reverse is not allowed.

## Interfaces

```go
// Sink is the projection target. Only one implementation is needed: SurrealDB.
// The file is not a Sink — it is the source of truth, outside this abstraction.
type Sink interface {
    // UpsertBatch writes a batch of logs idempotently. Writing the same id twice creates no duplicate row.
    UpsertBatch(ctx context.Context, logs []core.RequestLog) error
    // Query runs a structured history query (not raw SQL, see section 6).
    Query(ctx context.Context, q HistoryQuery) ([]HistoryRow, error)
    // Ping is the health probe the pump uses to decide whether to retry.
    Ping(ctx context.Context) error
    Close(ctx context.Context) error
}
```

The idempotency of `UpsertBatch` is the key: a watermark rollback (say, after the file is truncated
and re-aligned) re-pushes records already written, so dedup rides on `UPSERT` plus a deterministic
id, not on an "exactly once" guarantee that cannot be delivered.

**How the record id is derived**: `RequestLog` has no unique key today. Take
`sha256(time|source|client|requested|provider|model|latency_ms)`, keep the first 16 bytes and use
`stats:<hex>`. The same JSONL line always hashes to the same id, so re-pushing is idempotent. No
auto-increment ids — those demand strict ordering, and the pump's concurrent batches would collide.

## Cooldown state: full reconciliation, no increment

Cooldown differs from stats: it is **small and whole** state (`cooldown.json` holds at most a few
dozen entries today, and every `saveCooldowns` rewrites the whole file). So there is no incremental
log; reconciliation is full:

```text
after saveCooldowns() writes the file
   → mark dirty
   → the pump's next round sees dirty
   → transaction: DELETE cooldown; INSERT the current full set
```

- The transaction guarantees a reader sees either the old full set or the new one, never a state in
  between (the atomicity PRD F2 asks for).
- While the gateway is stopped the database holds the old full set, and the first reconciliation
  after startup corrects it — no replay log needed.
- The set is small, so delete-all/insert-all costs nothing worth counting; what it buys is "no
  ordering and no compensation to handle".
- Failure does not block: `saveCooldowns` only logs (current behavior), and the dirty flag stays for
  the next attempt.

## Query API: structured parameters, no raw SQL exposed

In the PRD I wrote `/api/stats/query` taking arbitrary SurrealQL. **That changes here**: it is an
injection surface that can run `DELETE` / `DEFINE`, and the moment the gateway is not on loopback it
means remote writes to the database.

Make it structured parameters:

```text
GET /api/stats/history
  ?from=2026-12-09T00:00:00Z
  &to=2026-12-09T12:00:00Z
  &model=claude-opus-4.5
  &status=error
  &group_by=model
  &limit=200
```

The server turns those parameters into parameterized SurrealQL (variable binding, no string
concatenation). When someone needs an ad-hoc raw query, it is allowed only with
`storage.surrealdb.allow_raw_sql: true` and a listener bound to `127.0.0.1` — off by default.

## Watermark and pump

**Watermark file**: `~/.xylem/surrealdb.watermark`, holding "how many lines have been projected". It
is written with the existing `fsx.WriteFileAtomic`, so a crash never leaves half a file.

**Pump loop**:

```text
every 1s, or every 200 accumulated entries (whichever comes first):
  1. read new lines from the file starting at the watermark
  2. parse them into []RequestLog, skipping bad lines (reuse the existing loadStats tolerance logic)
  3. sink.UpsertBatch
  4. success → advance the watermark and persist it
     failure → do not advance, exponential backoff (1s → 2s → 4s, capped at 30s), log one degradation entry
```

**Edges that must be handled**:

| Case | Handling |
|---|---|
| File trimmed (`trimStatsFile` rewrites it) | line numbers shift. The watermark records two values, `(line count, file size)`; on a size mismatch it re-pushes everything (idempotent, safe) |
| Watermark file lost | re-push from 0. Idempotent, just slow once |
| Process restart | continue from the watermark, no restart from scratch |
| Database recovery | the backoff retry picks up on its own, no explicit "switch back" |
| Shutdown | `Close` flushes once, then stops the pump |

**Why line numbers instead of byte offsets**: after a trim, line numbers can still be derived by
counting back from the end of the file (the existing `readStatsTail` already does exactly that);
byte offsets are worthless once the file is rewritten. The price is the size check on trim, listed in
the table above.

## Startup sequence

```text
main
 → core.CurrentRegistry()           // unchanged, get the gateway running first
 → store.Open(cfg.Storage.SurrealDB)
     ├─ enable=false          → return a nil sink, the pump does not start (default)
     ├─ cannot connect        → print a warning, return a nil sink (the gateway starts as usual)
     └─ connected             → create the schema (idempotent DEFINE), start the pump
```

**The key point: a database that will not start must not affect gateway startup.** Pin that down in
a test — run `NewGateway` with a config pointing at `ws://127.0.0.1:1` and assert that no error comes
back.

## Configuration

Following repo convention, behavior is controlled by config fields, with no CLI flags:

```json
{
  "storage": {
    "surrealdb": {
      "enable": false,
      "endpoint": "ws://127.0.0.1:20202",
      "namespace": "xylem",
      "database": "gateway",
      "allow_raw_sql": false,
      "batch_size": 200,
      "flush_interval_ms": 1000,
      "retention_days": 14,
      "sweep_interval_ms": 3600000
    }
  }
}
```

**There is no `username` / `password` in the config file** (see section 15): credentials are read
only from the `XYLEM_SURREAL_USER` / `XYLEM_SURREAL_PASS` environment variables. A sensitive value
must not land in a file that gets backed up, that `GET /api/config` returns, and that people paste
into issues.

`enable` defaults to `false`: a machine upgraded to this version behaves exactly as before, and
whoever wants the feature turns it on.

## Schema

```sql
DEFINE TABLE IF NOT EXISTS stats SCHEMAFULL;
DEFINE FIELD IF NOT EXISTS time       ON stats TYPE datetime;
DEFINE FIELD IF NOT EXISTS source     ON stats TYPE string;
DEFINE FIELD IF NOT EXISTS client     ON stats TYPE string;
DEFINE FIELD IF NOT EXISTS requested  ON stats TYPE string;
DEFINE FIELD IF NOT EXISTS provider   ON stats TYPE string;
DEFINE FIELD IF NOT EXISTS model      ON stats TYPE string;
DEFINE FIELD IF NOT EXISTS status     ON stats TYPE string;
DEFINE FIELD IF NOT EXISTS error      ON stats TYPE option<string>;
DEFINE FIELD IF NOT EXISTS latency_ms ON stats TYPE int;
DEFINE FIELD IF NOT EXISTS tokens_in  ON stats TYPE int;
DEFINE FIELD IF NOT EXISTS tokens_out ON stats TYPE int;
DEFINE FIELD IF NOT EXISTS cached_in  ON stats TYPE option<int>;
DEFINE FIELD IF NOT EXISTS intent     ON stats TYPE option<string>;
DEFINE FIELD IF NOT EXISTS score      ON stats TYPE option<float>;

DEFINE INDEX IF NOT EXISTS idx_time   ON stats FIELDS time;
DEFINE INDEX IF NOT EXISTS idx_model  ON stats FIELDS model;
DEFINE INDEX IF NOT EXISTS idx_status ON stats FIELDS status;
DEFINE INDEX IF NOT EXISTS idx_provider ON stats FIELDS provider;

DEFINE TABLE IF NOT EXISTS cooldown SCHEMAFULL;
DEFINE FIELD IF NOT EXISTS model       ON cooldown TYPE string;
DEFINE FIELD IF NOT EXISTS until       ON cooldown TYPE datetime;
DEFINE FIELD IF NOT EXISTS level       ON cooldown TYPE int;
DEFINE FIELD IF NOT EXISTS streak      ON cooldown TYPE int;
DEFINE FIELD IF NOT EXISTS hard_reason ON cooldown TYPE option<string>;
DEFINE INDEX IF NOT EXISTS idx_cooldown_model ON cooldown FIELDS model UNIQUE;
```

**One pitfall**: the existing `RequestLog.Time` is the string `"2006-01-02 15:04:05"` (see
`stats.go:334`), not RFC3339. Convert it to `time.Time` before projecting, or the datetime field
cannot hold it and the index cannot use it. Lines whose conversion fails are skipped as bad lines and
counted, without blocking the batch.

## Test strategy

Per repo rules, `make check` must stay deterministic (no external services):

| Layer | Runs | Content |
|---|---|---|
| Unit tests (default) | yes | watermark advance/rollback, id determinism, bad-line skip, backoff sequence, config parsing |
| Degradation tests (default) | yes | a fake Sink returns an error: the ledger still writes, the watermark does not advance, gateway startup does not fail |
| Integration tests | no | `//go:build surrealdb`, a real database, run `go test -tags surrealdb` by hand on this machine |

**The fake Sink is a necessity, not an option.** Without it, the two degradation tests above cannot
run in CI, and those two are exactly where this design is most likely to go wrong.

Three cases the integration tests must cover (run locally, paste the output into the PR description):
1. 1000 JSONL lines → pump → row count matches, spot-checked fields correct
2. Stop the database → write 10 entries → start the database → those 10 entries end up in the database
3. After a file trim the watermark is off → automatic full re-push → no duplicate rows

## PR breakdown

Per `docs/dev/workflow.md`, one issue, one branch:

| # | Issue | Branch | Deliverable | Depends on |
|---|---|---|---|---|
| 1 | store skeleton + config + fake Sink | `feat/store-skeleton` | `internal/store` interfaces, config parsing, unit tests | — |
| 2 | stats projection (watermark + pump + schema) | `feat/stats-projection` | end-to-end stats ingestion, degradation tests | #1 |
| 3 | history query API | `feat/stats-history-api` | `/api/stats/history`, structured parameters | #2 |
| 4 | cooldown reconciliation | `feat/cooldown-reconcile` | full reconciliation + transaction | #2 |
| 5 | console wired to history queries | `feat/console-history` | front-end query panel | #3 |
| 6 | config multi-instance sync (optional) | `feat/config-live-sync` | live query → `refresh()` | #4 |

**#1 and #2 can merge into one PR**: shipping interfaces with no implementation hides whether the
design works, and review cannot tell.

## Decisions made (2026-12-09)

| # | Question | Decision |
|---|---|---|
| 1 | Who runs SurrealDB | **docker-compose starts the database and the gateway together**, one stack, one lifecycle |
| 2 | History retention | **14 days**, swept on a schedule (see section 14: SurrealDB has no native TTL) |
| 3 | cooldown projection | **yes**, `/api/cooldown` into the console |
| 4 | Authentication | **docker-compose environment variables**; the config file stores no password |

## Retention: scheduled sweep, not TTL

**SurrealDB 4.0 has no native TTL**. `surrealdb/surrealdb#1317` ("Native TTL … would let the storage
engine handle cleanup") is still an open feature request, and `DEFINE TABLE` supports only
`CHANGEFEED` (change streams), with no expiry. So `DEFINE TABLE stats TTL 14d` is out — that is
syntax which does not exist, and writing it errors out at startup when the tables are created.

**Implementation: the sweep runs in the pump goroutine**, on a second ticker:

```text
every hour (or the configured sweep_interval_ms):
  DELETE stats WHERE time < time::now() - 14d
```

Why the pump, rather than a goroutine of its own or a separate cron container:

- it reuses the same connection and the same backoff logic, so the sweep stops with the database and
  heals with it
- no second process, one service less in docker-compose
- a failed sweep does not affect writes (the two paths do not block each other)

**14 days is configuration, not a constant**: `storage.surrealdb.retention_days: 14`. The sweep
statement binds `time::now() - $retention` as a variable, with no string concatenation.

**One behavioral difference worth spelling out**: `stats.jsonl` truncates by line count
(`maxStatsLines`, keeping the last N entries), while the database retains by time (14 days). Under
uneven load the two drift apart — at off-peak the file may hold only 2 days, at peak it may hold 20.
That is deliberate: the file serves "fast replay of the last N entries", the database serves
"arbitrary queries across 14 days", and the two goals were never the same one. Write it down here so
nobody later assumes they are.

## Two ways to run

One codebase, two topologies, differing only in config and how you start it. **Both must be
supported**, not compose alone:

| | A. docker-compose (database + gateway in one stack) | B. Local (database on the host) |
|---|---|---|
| Who runs the database | the `surrealdb` service in compose | an instance already on the host (systemd / manual / another docker, all fine) |
| endpoint | `ws://surrealdb:20202` | `ws://127.0.0.1:20202` |
| Where the gateway runs | the `gateway` service in compose | the host binary (`xylem serve`) |
| Authentication | injected from compose variables | same; an unauthenticated instance may leave it empty |
| Best for | a clean machine, the whole stack in one command | a SurrealDB that already runs on this machine |

**Why local mode is a hard requirement, not an option**: this machine already runs a SurrealDB on
`127.0.0.1:8000` for the knowledge base (`NS=ops` `DB=kb`). The gateway's own instance listens on
`127.0.0.1:20202` — two instances, one port each, cleaner than sharing one: a knowledge base restart
does not drag the gateway along, and the gateway's table creation and sweep never touch the knowledge
base's tables. The port is `20202` precisely to stay clear of the taken `8000`.

### A. docker-compose

```yaml
services:
  surrealdb:
    image: surrealdb/surrealdb:v4.0.1
    command: start --user ${SURREAL_USER} --pass ${SURREAL_PASS} --bind 0.0.0.0:20202 surrealkv:/data/xylem.db
    volumes:
      - surreal-data:/data
    environment:
      SURREAL_USER: ${SURREAL_USER}
      SURREAL_PASS: ${SURREAL_PASS}
    ports:
      # host tools (surreal sql / the console) use this port; container-to-container traffic does not
      - "127.0.0.1:20202:20202"
    # note: the surrealdb image has no curl, so it cannot run a container healthcheck;
    # the readiness check lives on the gateway side (the start script waits for /ready, 60s timeout, then starts degraded)

  gateway:
    build: .
    depends_on:
      surrealdb:
        condition: service_healthy
    environment:
      XYLEM_SURREAL_ENDPOINT: ws://surrealdb:20202
      XYLEM_SURREAL_USER: ${SURREAL_USER}
      XYLEM_SURREAL_PASS: ${SURREAL_PASS}
    ports:
      - "127.0.0.1:10178:10178"
```

`depends_on: service_healthy` gives the happy path a clean start. It does **not replace** the
degradation logic: when the database restarts at runtime, `store` still retries with the backoff from
section 8, independent of compose's start order.

### B. Local

```bash
# 0. with no instance at hand, start one (20202 avoids the 8000 the knowledge base uses)
surreal start --user "$SURREAL_USER" --pass "$SURREAL_PASS" \
  --bind 127.0.0.1:20202 surrealkv:~/.xylem/surreal.db

# 1. confirm the database is up (skip step 0 if this machine already runs one)
curl -fsS http://127.0.0.1:20202/health

# 2. turn the config on (the storage section of ~/.xylem/config.json)
#    {
#      "storage": {"surrealdb": {
#        "enable": true,
#        "endpoint": "ws://127.0.0.1:20202",
#        "namespace": "xylem", "database": "gateway"
#      }}
#    }

# 3. set these two only for an instance that wants authentication; leave them empty for one that does not
export XYLEM_SURREAL_USER=root
export XYLEM_SURREAL_PASS=secret

# 4. start the gateway
xylem serve
```

Local mode ships no compose file and does not touch system services — the database's lifecycle
belongs to the host, and the gateway only connects, never starts it. That is consistent with section
8, "a database that will not start must not affect gateway startup": if it cannot connect, it
degrades and the ledger keeps writing to the file.

### Authentication precedence

```text
XYLEM_SURREAL_USER / XYLEM_SURREAL_PASS (environment variables)
        ↓ neither set
anonymous connection (a legal mode when SurrealDB runs with auth disabled)
        ↓ the server refuses
error at startup, telling the operator to set the environment variables — no silent degradation
```

- **The config file never holds a password**: it gets backed up, `GET /api/config` returns it, and
  people paste it into issues.
- **An unauthenticated instance is legal**: local development often starts with
  `surreal start --unauthenticated` or with the default credentials, and empty credentials must work
  there — startup must not refuse just because "no password is set".
- **Warn on non-loopback without auth**: when `endpoint` points somewhere other than
  `127.0.0.1`/`localhost`/a compose service name and no credentials are set, log one warning at
  startup. It does not block startup (this may be a trusted internal network), but the operator has
  to see it.
- **Only an authentication failure exits**; a connection failure does not — the first is a config
  error, the second is temporary unavailability.

**Health checks use HTTP, not WebSocket**: `curl` against `/health` is enough; a WebSocket handshake
depends on more pieces, and the simpler a health check is, the less often it raises a false alarm.
