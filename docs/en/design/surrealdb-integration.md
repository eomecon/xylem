# PRD: xylem-gateway SurrealDB integration

## One sentence

Move the gateway's runtime state (request log, model cooldown, config) off local JSON files and into SurrealDB, unlocking querying, aggregation and live subscriptions, and paving the way for multi-instance deployment and knowledge base integration.

## Who uses it, and the typical scenarios

### Scenario 1: An operator queries the error rate

```text
$ curl http://localhost:10178/api/stats/query \
  -d '{"sql": "SELECT model, count() AS errors FROM stats WHERE error IS NOT NONE AND time > time::now() - 1h GROUP BY model"}'

→ {
  "results": [
    {"model": "claude-opus-4.5", "errors": 12},
    {"model": "gpt-4o", "errors": 3}
  ]
}
```

**Not possible today**: stats.jsonl has to be loaded into memory in full, then filtered and aggregated by hand.

### Scenario 2: Live console refresh

```text
[console frontend]
1. Open a WebSocket connection to /api/stats/live
2. Subscribe to changes on the stats table
3. The console refreshes itself every time a request completes; no polling
```

**Not possible today**: the console polls `/api/stats` every 5 seconds — high latency and wasted bandwidth.

### Scenario 3: Config shared across instances

```text
[instance A] changes the config: adds a new provider
[instance B] receives the change over a live query and reloads the config automatically
```

**Not possible today**: each instance reads its own config.json, so every change has to be copied to every machine.

### Scenario 4: Knowledge base integration (future)

```text
[user] asks "how do I configure an Anthropic provider"
[gateway]
1. Retrieves the relevant documents from the knowledge table in SurrealDB (vector + BM25)
2. Injects them into the agent context
3. Returns the answer
```

**Not possible today**: there is no vector retrieval, only full-text search.

## Scope (in)

### F1 Request log migration (stats)

**Data model**:

```sql
DEFINE TABLE stats SCHEMAFULL;
DEFINE FIELD time ON stats TYPE datetime;
DEFINE FIELD source ON stats TYPE string;  -- openai / anthropic / responses
DEFINE FIELD client ON stats TYPE string;  -- Claude Code / Codex CLI / curl
DEFINE FIELD requested ON stats TYPE string;
DEFINE FIELD provider ON stats TYPE string;
DEFINE FIELD model ON stats TYPE string;
DEFINE FIELD status ON stats TYPE string;  -- ok / error
DEFINE FIELD error ON stats TYPE option<string>;
DEFINE FIELD latency_ms ON stats TYPE int;
DEFINE FIELD tokens_in ON stats TYPE int;
DEFINE FIELD tokens_out ON stats TYPE int;
DEFINE FIELD cached_in ON stats TYPE option<int>;
DEFINE FIELD intent ON stats TYPE option<string>;  -- chat / code / reasoning / long
DEFINE FIELD score ON stats TYPE option<float>;

DEFINE INDEX idx_time ON stats FIELDS time;
DEFINE INDEX idx_model ON stats FIELDS model;
DEFINE INDEX idx_status ON stats FIELDS status;
```

**API**:

```text
GET /api/stats
→ returns the 200 most recent requests (compatible with the existing endpoint)

GET /api/stats/query?sql=SELECT ...
→ runs a SurrealQL query and returns the results

GET /api/stats/live
→ WebSocket endpoint that subscribes to live changes on the stats table
```

**Fallback strategy**:
- When SurrealDB is unavailable, write back to stats.jsonl (keeping the existing logic)
- Probe the SurrealDB connection at startup; on failure, print a warning and degrade

**Acceptance criteria**:
- Request log written to SurrealDB, latency < 5ms (local WebSocket)
- `/api/stats` returns a format compatible with the existing endpoint
- `/api/stats/query` accepts arbitrary SurrealQL
- When SurrealDB is unavailable, it degrades to file storage automatically

### F2 Cooldown state migration (cooldown)

**Data model**:

```sql
DEFINE TABLE cooldown SCHEMAFULL;
DEFINE FIELD model ON cooldown TYPE string;
DEFINE FIELD until ON cooldown TYPE datetime;
DEFINE FIELD level ON cooldown TYPE int;
DEFINE FIELD streak ON cooldown TYPE int;
DEFINE FIELD hard_reason ON cooldown TYPE option<string>;

DEFINE INDEX idx_model ON cooldown FIELDS model UNIQUE;
```

**API**:

```text
GET /api/cooldown
→ returns every model currently in cooldown

POST /api/cooldown/clear
→ clears the cooldown state for the given model
```

**Transaction guarantee**:
- Updating the cooldown state and updating the health stats must happen inside one transaction
- So no intermediate state can be read (cooldown updated, health not yet)

**Fallback strategy**:
- When SurrealDB is unavailable, write back to cooldown.json
- Import the initial data from cooldown.json into SurrealDB at startup

**Acceptance criteria**:
- Cooldown state written to SurrealDB
- Transactions guarantee atomicity
- When SurrealDB is unavailable, it degrades to file storage automatically

### F3 Config migration (config, optional)

**Data model**:

```sql
DEFINE TABLE config SCHEMAFULL;
DEFINE FIELD key ON config TYPE string;
DEFINE FIELD value ON config TYPE any;
DEFINE FIELD updated_at ON config TYPE datetime;

DEFINE INDEX idx_key ON config FIELDS key UNIQUE;
```

**API**:

```text
GET /api/config
→ returns the full config

PUT /api/config
→ updates the config (transaction)

GET /api/config/live
→ WebSocket endpoint that subscribes to config changes
```

**Multi-instance sync**:
- Instance A changes the config → written to SurrealDB
- Instance B receives the change over a live query → reloads automatically

**Fallback strategy**:
- When SurrealDB is unavailable, read and write the local config.json
- Import config.json into SurrealDB at startup (if SurrealDB is empty)

**Acceptance criteria**:
- Config written to SurrealDB
- Instances stay in sync through live queries
- When SurrealDB is unavailable, it degrades to file storage automatically

### F4 Console integration

**Live subscription**:
- The console subscribes to stats changes over WebSocket
- The console refreshes itself every time a request completes

**Query UI**:
- A SurrealQL input box
- Saved queries

**Acceptance criteria**:
- The console refreshes live, latency < 1s
- Custom SurrealQL queries are supported

### F5 Data migration tool

**CLI commands**:

```bash
xylem migrate stats --from stats.jsonl --to surrealdb://localhost:8000
xylem migrate cooldown --from cooldown.json --to surrealdb://localhost:8000
xylem migrate config --from config.json --to surrealdb://localhost:8000
```

**Acceptance criteria**:
- Import from JSON/JSONL into SurrealDB
- The import can be interrupted and resumed
- Data consistency is checked after the import

## Out of scope

- **No vector retrieval**: SurrealDB supports vector indexes, but knowledge base integration is a separate PRD
- **No distributed deployment**: SurrealDB supports clustering, but a single instance is enough for now
- **No data sharding**: the stats table is partitioned by time, and SurrealDB handles that itself
- **No backup and restore**: SurrealDB ships `EXPORT` / `IMPORT`, so no extra tooling is needed
- **No permission management**: SurrealDB supports RBAC, but the current single-user setup doesn't need it

## Technical choices

### SurrealDB version

- **Server**: SurrealDB 4.0.1 (current latest stable)
- **Go SDK**: `github.com/surrealdb/surrealdb.go/v2` v2.0.1
- **Go version**: 1.24+ (the project is on 1.26, so fine)

### Connection

- **Protocol**: WebSocket (`ws://localhost:8000`)
- **Why**: it supports live queries, transactions and automatic reconnect
- **Alternative**: HTTP (`http://localhost:8000`), which does not support live queries

### Authentication

- **User**: root (`root` / `root`)
- **Namespace**: `xylem`
- **Database**: `gateway`

### Naming

- Table names: lowercase plural (`stats`, `cooldown`, `config`)
- Field names: lowercase with underscores (`tokens_in`, `latency_ms`)
- Index names: `idx_<field>` (`idx_time`, `idx_model`)

## Implementation plan

### Phase 1: stats migration (2 weeks)

**Week 1**:
1. Install SurrealDB 4.0.1 locally
2. Create `internal/store/stats.go` to wrap SurrealDB operations
3. Implement `RecordStats()` to write to SurrealDB
4. Implement the fallback: write to stats.jsonl when SurrealDB is unavailable

**Week 2**:
1. Implement the `/api/stats/query` endpoint
2. Implement the `/api/stats/live` WebSocket endpoint
3. Write the data migration tool, `xylem migrate stats`
4. Integration tests: query, live subscription, fallback

**Acceptance**:
- Request log written to SurrealDB, latency < 5ms
- `/api/stats/query` accepts arbitrary SurrealQL
- When SurrealDB is unavailable, it degrades to file storage automatically

### Phase 2: cooldown migration (1 week)

**Week 3**:
1. Create `internal/store/cooldown.go`
2. Implement the `UpdateCooldown()` transaction
3. Implement the fallback
4. Write the data migration tool, `xylem migrate cooldown`

**Acceptance**:
- Cooldown state written to SurrealDB
- Transactions guarantee atomicity
- When SurrealDB is unavailable, it degrades automatically

### Phase 3: console integration (1 week)

**Week 4**:
1. Switch the console to a WebSocket subscription for stats changes
2. Add the SurrealQL query input box
3. Support saved queries

**Acceptance**:
- The console refreshes live, latency < 1s
- Custom SurrealQL queries are supported

### Phase 4: config migration (optional, 1 week)

**Week 5**:
1. Create `internal/store/config.go`
2. Implement multi-instance sync (live query)
3. Implement the fallback
4. Write the data migration tool, `xylem migrate config`

**Acceptance**:
- Config written to SurrealDB
- Instances stay in sync through live queries

## Evaluation criteria

### Performance

- **Write latency**: stats written to SurrealDB < 5ms (local WebSocket)
- **Query latency**: `SELECT count() FROM stats` < 100ms (1M records)
- **Live subscription**: change pushed to the console < 1s

### Reliability

- **Fallback trigger**: when SurrealDB is unavailable, switch to file storage within 5s
- **Data consistency**: transactions keep the cooldown + health update atomic
- **Recovery**: when SurrealDB comes back, switch over automatically without losing intermediate data

### Compatibility

- **API compatibility**: `GET /api/stats` returns the same format as the existing endpoint
- **Data migration**: import from JSON/JSONL into SurrealDB with no data loss
- **Transparent fallback**: the user never notices; the fallback event is logged

## Dependencies and open questions

| Dependency | Status | Notes |
|------|------|------|
| SurrealDB 4.0.1 | To install | Docker or the binary |
| Go SDK v2.0.1 | To integrate | `go get github.com/surrealdb/surrealdb.go/v2` |
| WebSocket library | ✅ Available | `internal/sse` can be reused |
| Console frontend | ✅ Available | Needs rework to subscribe over WebSocket |

## Risks and mitigations

### Risk 1: SurrealDB is unavailable

**Impact**: the gateway cannot write logs or update cooldown state

**Mitigation**:
- Fall back to file storage (keeping the existing logic)
- Probe the SurrealDB connection at startup and print a warning on failure
- Monitor SurrealDB health and alert

### Risk 2: WebSocket connection drops

**Impact**: the live subscription stops

**Mitigation**:
- The SDK reconnects on its own (`WithReconnectAttempts(10)`)
- Once reconnecting fails, fall back to polling

### Risk 3: Data lost in migration

**Impact**: historical logs and cooldown state are lost

**Mitigation**:
- Back up the JSON/JSONL files before migrating
- Verify data consistency after the migration
- Keep the original files for 7 days so a rollback stays possible

### Risk 4: Performance regression

**Impact**: SurrealDB queries are slower than file storage

**Mitigation**:
- Local WebSocket, latency < 5ms
- Index optimization (time, model, status)
- Cache query results (1s TTL)

## Handoff to the next person

1. Install SurrealDB 4.0.1 locally (Docker recommended)
2. Create the `internal/store/` directory to wrap SurrealDB operations
3. Implement the Phase 1 stats migration
4. Write the data migration tool
5. Integration tests: query, live subscription, fallback

## Changelog

- **v1.0** (2026-12-09): initial version
