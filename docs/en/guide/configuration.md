# Configuration

## Write it once, then forget about it

Every agent keeps its config somewhere else, under its own field names and format. Get one wrong and it usually won't complain — it just quietly falls back to a default, and you find out from the output.

`xylem tui` turns that into two choices: which agent, which model. It writes the file, backing it up as `*.bak-<timestamp>` first.

If you'd rather write it by hand, the config file lives at `~/.xylem/config.json` (always saved with two-space indentation):

- Directory permissions `0700`, file permissions `0600`
- The `AI_GATEWAY_CONFIG` environment variable can point at another path
- The gateway **never creates** the config on its own; a missing file is a startup error

## Example

See [`config/example.json`](../../../config/example.json):

```json
{
  "api_key": "sk-<platform key: client → gateway>",
  "language": "zh",
  "providers": [
    {
      "name": "opencode",
      "api_type": "openai",
      "base_url": "https://opencode.ai/inference/go/v1",
      "api_key": "<provider key>",
      "timeout_ms": 120000,
      "models": [
        { "name": "deepseek-v4.1-flash", "display": "DeepSeek V4.1 Flash",
          "quality": 0.8, "cost": 0.02, "latency_ms": 900, "max_context": 128000 }
      ]
    }
  ],
  "routing": {
    "intent": {
      "chat": { "quality_band": 0.55, "cost_weight": 0.75, "latency_weight": 0.25 }
    }
  },
  "cache": { "mode": "auto", "ttl": "5m" },
  "trajectory": { "enable": true, "retention_days": 14 },
  "knowledge": { "enabled": true, "min_confidence": 0.5, "max_injects": 3, "cross_repo": false },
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

The order of the `providers` array is the priority and fallback order; `routing` only overrides scoring
weights per intent (the whole block can be left out).
The old `preference` / `strategy` / `preference_order` / `fallback_chain` keys no longer take effect;
`preference_order` is read once for migration and dropped when the config is saved.

## Stats file

Request stats are kept separately in `~/.xylem/stats.jsonl`, one request record per line (time, source,
client, requested model, actual routing, status, latency, tokens). After a restart the counters and the
most recent 200 records are restored from that file; past 5000 lines it is trimmed to the most recent
2000. Delete the file to reset everything.

## Fields

**Top level**

| Field | Description |
|---|---|
| `api_key` | **Deprecated**: no longer used for authentication. Clients use a device token (`xylem login`); local and LAN access need no login |
| `language` | UI language, `zh` / `en`; empty follows the system |
| `providers[]` | Provider list; array order = provider priority = failure fallback order |
| `routing.intent` | Per-intent overrides for the quality band / cost / latency weights; built-in values apply when omitted (see `docs/design/routing.md`) |

**provider**

| Field | Description |
|---|---|
| `name` | Provider name, also the prefix of `provider:model` |
| `api_type` | `openai` or `anthropic` |
| `base_url` | Upstream address; must include the version segment, e.g. `.../v1` |
| `api_key` | Provider key |
| `timeout_ms` | Timeout for a single request |
| `enabled` | On by default; `false` disables |
| `models[]` | Models available on this provider |

**model**

| Field | Description |
|---|---|
| `name` | Real upstream model name |
| `display` | Name shown in the console; empty uses `name` |
| `quality` / `cost` / `latency_ms` | Selection weights: 0–1 / relative cost / milliseconds |
| `max_context` | Context window, used for `auto` filtering |
| `enabled` | On by default; `false` disables |

## Language

- Resolution order: `--lang` > `XYLEM_LANG` > `language` in the config > system locale (`LC_ALL` / `LC_MESSAGES` / `LANG`)
- A system locale that is not Chinese means English
- `xylem lang <zh|en>` writes the choice back to this file; the toggle in the top-right of the console writes it too

## Authentication and key handling

The inference endpoints (`/v1/*`) authenticate in two ways:

| Source | Description |
|---|---|
| Local / LAN | Loopback and RFC1918 private addresses pass straight through (the source address of a docker port mapping is a bridge private address, which counts here too) |
| Device token | A remote client runs `xylem login` once; the token is issued after browser confirmation and stored in `~/.xylem/credentials.json` |

- Only the SHA-256 hash of a token is stored (the `auth_token` table in SurrealDB); the raw value is returned once, when it is issued
- Valid for 90 days by default and unaffected by gateway restarts; the console can list and revoke tokens
- `XYLEM_AUTH_TRUST_CIDRS` overrides the default trusted ranges; `XYLEM_AUTH_REQUIRE_LOCAL=1` demands a token even on the local machine
- `api_key` in `config.json` is deprecated and takes no part in authentication
- `GET /api/config` masks the provider `api_key`; when a masked value comes back on save, the original is kept
- Never commit, print or log a provider key

## Prompt cache

The `cache` section decides whether the gateway attaches prompt cache markers to the `/messages` requests
it sends to **Anthropic-protocol** upstreams (`api_type: anthropic`). It only controls what the gateway
sends on the client's behalf; inbound requests are untouched. Upstreams that are not Anthropic are
unaffected. Omitting the section means `auto`.

| Field | Description |
|---|---|
| `mode` | `auto` / `passthrough` / `off`; **an empty value and an invalid one both collapse to `auto`**, so `auto` is the default |
| `ttl` | `5m` / `1h` / empty (empty = the upstream's own default). Markers the gateway adds use it; if the client wrote its own `ttl`, the client's wins |

- `auto`: when the client sends **no** `cache_control`, the gateway adds a **request-level** `cache_control: {"type":"ephemeral"}`
  to the outbound request (Anthropic's automatic caching: one field covers the whole prefix and moves with each turn);
  when the client sent markers they are kept as-is, and the configured `ttl` is filled in only where the client left
  `ttl` unset
- `passthrough`: send exactly what the client wrote; the gateway adds no marker at all
- `off`: not a single cache marker, and the outbound body is byte-for-byte what it was before the upgrade

⚠️ `auto` **rewrites the Anthropic outbound payload**: after the upgrade, even with no `cache` section in the
config file at all, a client that sends no markers receives a request-level `cache_control` from the gateway.
This is not purely additive. To keep the pre-upgrade bytes, write `"mode": "off"`; to follow the client only and
never add anything yourself, write `"mode": "passthrough"`.

## Trajectory

The `trajectory` section records what an agent actually did, which command failed and how it was fixed, as a
process ledger (`~/.xylem/trajectory.jsonl`) beside the request ledger in `stats.jsonl`. **On by default.**

On by default means written to disk by default, so here is what gets written: one line per request, holding the
client / model / repo_hash, the **first 200 characters** of this turn's assistant reply, the names and argument
hashes of tool calls, the commands executed, exit codes, a stderr excerpt (first 500 characters, `sk-…` masked,
home directory folded to `~`), token counts and a timestamp. Full conversations are never written.

| Field | Description |
|---|---|
| `enable` | Master switch, `true` by default; only an explicit `false` turns it off |
| `enable_repos` | Repository allowlist; when non-empty, only matching repositories are recorded |
| `exclude_repos` | Repository denylist; a match is not recorded, and the denylist beats the allowlist |
| `retention_days` | WAL retention in days, `14` by default; `<= 0` and an omitted value are both treated as 14, and there is no way to disable the cleanup |

Each entry in a repository list can be a repo_hash, a `remote.origin.url`, or the base name of the working
directory (case-insensitive).

Writes are strictly side-channel: a failed disk write logs one warning, and the forwarded request neither fails
nor blocks. To keep it off disk, write `"trajectory": { "enable": false }` explicitly; no new lines are appended
afterwards, and an existing file can be deleted by hand.

## Knowledge injection

When the previous tool result **failed**, the gateway looks up past fixes for the same error and turns the most
credible few into a single system message at the front of the conversation (marked `[XYLEM_KNOWLEDGE]`), so the
model sees the historical fix before it acts. With the switch off, or no match worth injecting, the step is a
no-op. On by default.

| Field | Description |
|---|---|
| `enabled` | Master switch, `true` by default (on unless written as `false`) |
| `min_confidence` | Confidence floor, `0.5` by default; matches below it are not injected |
| `max_injects` | Most entries injected at once, `3` by default |
| `cross_repo` | Whether cross-repository matches are allowed (generic fixes with an empty repo_hash), `false` by default |

Where the data comes from: injection relies on past fixes already in SurrealDB — it queries the projection when
the database is available and falls back to scanning the local trajectory WAL when it is not (so injection still
works as long as `trajectory` is on and this machine has history). With data in neither place the query returns
empty, nothing is injected and nothing errors — an injection failure is always a no-op and never fails the request.

Omitting the section behaves the same as the defaults (on); to turn it off, write `"knowledge": { "enabled": false }`.

## SurrealDB projection

`storage.surrealdb` decides whether runtime state (request history, trajectory, fix knowledge) is projected into
SurrealDB for structured queries. **On by default**; only an explicit `false` turns it off, and once off only the
local file ledgers (`stats.jsonl` / `trajectory.jsonl`) are used. Full steps for starting the database and wiring
it in are in [SurrealDB integration](surrealdb.md).

| Field | Description |
|---|---|
| `enable` | Master switch, `true` by default; write `false` to disable |
| `endpoint` | WebSocket address, `ws://127.0.0.1:20202` by default; inside compose it is `ws://surrealdb:20202` |
| `namespace` | `xylem` by default |
| `database` | `gateway` by default |
| `allow_raw_sql` | Whether `/api/stats/query` accepts raw SurrealQL, `false` by default; only recommended while listening on loopback |
| `batch_size` | Rows per batch for the projection pump, `200` by default |
| `flush_interval_ms` | Flush interval for the projection pump, `1000` by default |
| `retention_days` | History retention in days, `14` by default; expired rows are cleared by a scheduled `DELETE` (not native TTL) |
| `sweep_interval_ms` | Sweep interval, `3600000` (1 hour) by default |

**An unavailable database degrades; it does not take the gateway down**:

- Enabled by default (or explicitly `true`) but the database **cannot be reached** (address unreachable, instance
  not started): startup logs one warning, the gateway falls back to the file ledger and keeps serving; the
  projection reconnects by itself once the database is up
- **Authentication failure** (database up, credentials wrong): startup fails and exits only when `"enable": true`
  was written **explicitly** — a misconfiguration should not be swallowed silently; with the default-on setting
  (no `enable` written) an auth failure also falls back to the file ledger, with one warning
- The data available to `knowledge` injection comes from the database or the local trajectory WAL: with no
  database it falls back to scanning the WAL, and with no local history either the query returns empty, nothing
  is injected and nothing errors
- An explicit `"enable": false` means no database connection at all, only the file ledger

**Credentials never go in the config file**: they are read only from the `XYLEM_SURREAL_USER` / `XYLEM_SURREAL_PASS`
environment variables. `config.json` gets backed up, returned by `GET /api/config` and pasted into issues, so a
password written there is a leak. For an unauthenticated instance (`surreal start --unauthenticated`), leave both
variables empty.

## Runaway loop breaker

When one session sends four identical tool calls in a row, the gateway returns a synthetic reply (body contains
`XYLEM_LOOP_BREAKER`) that tells the model to change approach, and stops calling the upstream.

- Session identification order: the `X-Session-Id` / `X-Opencode-Session` / `X-Conversation-Id` /
  `X-Claude-Code-Session-Id` / `X-Claude-Session-Id` headers → a client feature hash (client + tools + first user
  message) → no breaker when neither identifies a session
- A client can switch it off for one request with `X-Xylem-Breaker: off`
- Operators switch it off entirely with `XYLEM_BREAKER_ENABLED=false` (`0` / `off` / `no` are synonyms); unset means on
- After a trip the session enters a 90-second cooldown that keeps intercepting; when the cooldown ends one request
  passes through and the window restarts
- Session state is held in memory and cleaned up in the background after 10 minutes idle

## Migration

Older versions kept `config.json` at the repository root. If startup finds the old file and
`~/.xylem/config.json` does not exist, it migrates automatically and says so in the terminal; the old file is
left untouched.
