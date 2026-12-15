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
  "cache": { "mode": "auto", "ttl": "5m" }
}
```

The order of the `providers` array is the priority and fallback order; `routing` only overrides scoring
weights per intent (the whole block can be left out).
The old `preference` / `strategy` / `preference_order` / `fallback_chain` keys no longer take effect;
`preference_order` is read once for migration and dropped when the config is saved.
A leftover `trajectory` or `knowledge` section is ignored on load and dropped on the next save; it does not stop startup.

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

- Only the SHA-256 hash of a token is stored, in `auth_tokens.json` in the config directory (mode 0600); the raw value is returned once, when it is issued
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
