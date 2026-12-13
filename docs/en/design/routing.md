# Routing

## Several providers — which one to pick

You've configured several providers and models. A request comes in — which one handles it? Pin one model and a single outage breaks the whole chain; leave it to each client and every agent has to write its own fallback logic.

Xylem turns selection into three forms, covering every case:

| Form | Behavior |
|---|---|
| `auto` or empty | Classify the intent first, then score candidates by quality band plus cost/latency, skipping models whose context window is too small |
| A concrete model name, such as `deepseek-v4.1-flash` | Exact match across providers, in provider order |
| `provider:model`, such as `opencode:deepseek-v4.1-flash` | Pinned to that provider, with no cross-provider fallback |
| An unknown model name, such as `xylem-auto-1.1` | Treated as `auto`, so agents can write their own aliases |

## Order is priority

The order of the `providers` array in the config is the provider priority, and also the fallback order:

- Requests try providers from top to bottom; when a provider fails (its models included), the next one is used automatically
- On the console's providers page you can drag cards or click `↑` `↓` to reorder; saving takes effect immediately
- The order of the model array only breaks ties in scoring (stable sort), and can likewise be dragged or moved with the buttons
- The legacy `routing.preference_order` is still read once; from then on the array order wins, and the field is dropped when the config is saved
- `routing.fallback_chain`, `routing.strategy` (including `round_robin`) and the "Routing rules" page have been removed

## Intent

Every request is classified first, and the result goes into the request trace (`intent`) and the stats (`by_intent`):

| Intent | Signal |
|---|---|
| `long` | Conversation content ≥ 200KB (about 50k tokens of English / 60–100k tokens of Chinese) |
| `code` | Carries `tools` definitions (an agent turn), or the last user message hits code or error keywords |
| `reasoning` | The last user message hits analysis, trade-off or why keywords |
| `chat` | Everything else |

Classification looks only at the **last user message** plus request shape (tools, size), never at the system prompt or the history:
an agent's system prompt carries code vocabulary on every turn, and scanning the whole text would turn every request into `code`. The
rules live in `internal/core/router_intent.go`.

## Scoring

Candidate models within one provider are scored by intent:

```
score = in_band(0 or -10+quality) + cost_weight×(1-normalized cost) + latency_weight×(1-normalized latency) - health_penalty
```

- **Quality band**: models below `best quality × (1-band)` drop out of the band (`-10+quality`); out-of-band models are ordered by quality and stay in the candidate set as a fallback
- Cost and latency are min-max normalized **within the current candidate set**, which is what makes the weights meaningful
- Latency prefers the mean from live health stats, falling back to the model's configured `latency_ms`
- Health penalty = error rate × 2 (counted once there are ≥ 5 samples); failing models rank lower but are not dropped

Default weights (`routing.intent` can override per intent; fields you leave out keep their defaults):

| Intent | Quality band | Cost weight | Latency weight | min_context |
|---|---|---|---|---|
| `chat` | 55% | 0.75 | 0.25 | – |
| `code` | 15% | 0.60 | 0.40 | – |
| `reasoning` | 10% | 0.70 | 0.30 | – |
| `long` | 40% | 0.70 | 0.30 | 200000 |

```json
"routing": {
  "intent": {
    "chat": { "quality_band": 0.35, "cost_weight": 0.8 }
  }
}
```

When every quality score is 0 (nothing configured), the quality band has no effect and ranking reduces to cost/latency.

## Score traces and verification

The trace of every successful request carries the breakdown for the model that served it (`recent[].score` from `GET /api/stats`):

| Field | Meaning |
|---|---|
| `score` | Total score, the sum of the four terms below |
| `band_base` | 0 inside the band, `-10 + quality` outside it |
| `cost_term` / `latency_term` | Weighted cost/latency score (each one maxes out at its weight) |
| `health_penalty` | Error rate × 2, 0 when there are no samples |
| `quality` / `cost` / `latency_ms` / `intent` | Input snapshot taken at scoring time |

`intent_stats` aggregates by intent, so you can see which component a change came from:

```
intent_stats.chat = { requests, errors, tokens_in, tokens_out, cached_in, score_samples, avg_score }
```

The console's "Distribution by intent" table is this data; the routing column of recent requests shows the total score, and hovering
reveals the full breakdown. Older ledger rows have no `score` field, so when replaying, `score_samples` only counts requests that carry a score.

## Fallback

- After the preferred provider fails, move to the next one in provider order; when the request names a model that provider does not have, use that provider's highest-scoring model for the intent
- When a provider has several accounts configured (`accounts`), they rotate within the provider (switching the key is not a reroute and does not consume reroute budget)
- The `provider:model` form does not fall back: if the target provider fails, the error is returned directly

### Failure-aware rerouting

Moving to the next provider is not unconditional: the error is classified first (`ClassifyFailure` in `internal/core/fallback.go` — a single function returning an enum).

| Class | Triggered by | Reroute |
|---|---|---|
| `rate_limited` | 429 | Yes |
| `quota_exceeded` | 402, or `insufficient_quota` / out-of-credit wording in the error body | Yes |
| `capacity` | 503 / 529, or `at capacity` / `overloaded` in the error body | Yes |
| `upstream_5xx` | Any other 5xx | Yes |
| `network` | Connection failure, reset, TLS, or a timeout waiting for response headers | Yes |
| `auth_failed` | 401 / 403 (without quota wording) | Yes, to another provider with a different key |
| `client_error` | 400 / 404 / 413 / 422 and the like | **No**, returned unchanged |

Rules:

- **At most 2 reroutes per request** (`routing.fallback.max_reroutes`, where `0` means no rerouting); the same upstream (`provider/model`) is tried only once per request, and once the reroute budget is spent the gateway stops
- When every candidate fails, return **the last upstream's original status code and error body** (`upstream_error`) rather than swallowing them into a generic error: only by seeing the 429 can a client back off on its own
- A streaming request reroutes only **before any block has been written to the client**; a failure after streaming has started does not reroute (a replay would make the client see half an answer twice). Because writing the SSE header locks in the 200, the stream object is **created on the first chunk**, so a failure with "no block written yet" can still return the upstream's real status code
- Design trade-off: account rotation is the same upstream with another key and is not a reroute; cooldown reordering (`router_cooldown.go`) only changes order, not selection. Neither consumes reroute budget

Trace: each `stats.jsonl` record gains a `fallback` field (existing fields are unchanged):

```json
"fallback": {
  "attempts": [{"provider": "openai", "model": "gpt-4o", "reason": "rate_limited", "status": 429}],
  "served": "anthropic/claude-sonnet",
  "reroutes": 1
}
```

`GET /api/fallback` aggregates the same data (counts by reason and by target upstream, plus the most recent reroute records); it backs
the "Reroutes and failure reasons" card on the console's "Request stats" page.

### Quota limits (estimated)

`providers[].daily_token_limit` / `monthly_token_limit` and `models[].daily_token_limit` /
`monthly_token_limit` are optional. When set, candidate ordering makes "estimated usage from the ledger has exceeded the limit" its
**first constraint**: over-limit candidates move after those within the limit (order only, never dropped — an over-limit provider must still
be able to answer, it just stops being preferred).

These numbers **are estimates**: no provider offers an endpoint to query the balance, so the gateway can only add up the tokens in
`stats.jsonl` per day or per month. Another machine or process using the same account, or a provider resetting quota mid-month, will make
the estimate disagree with the real remaining balance, so it is used for ordering only and never blocks a request.

## Disabling

Both providers and models support `enabled: false`:

- Disabled entries do not appear in `/v1/models`
- None of the three addressing forms — `auto`, a concrete model name, `provider:model` — selects a disabled entry
- A missing `enabled` means enabled (old configs need no migration)

## Context window

A model can set `max_context` (tokens). Selection estimates request tokens as `characters/4` and skips models whose window is too small;
when that leaves no candidates, the window limit is lifted once and selection retries instead of failing outright.

## Assessing whether the intent rules fit

`classfile` is this repository's intent classification rule set (the `signal` table in `router_intent.go`). To judge whether it fits your
case, check the four points below instead of going by feel:

1. **Agent turns**: any request carrying `tools` is `code`. If your product keeps tool definitions on for small talk, `chat`
   will never reach a cheap model — in that case demote the `tools` signal to a weight instead of a hard decision.
2. **Language coverage**: keywords exist for both Chinese and English, but other languages rely only on the English words in `code`/`reasoning`.
   Hit rates will be low there and results degrade to `chat` (the cheapest); nothing errors, but you may get a model that is not capable enough.
3. **Long-document threshold**: 200KB is bytes. If your normal requests already carry 100k lines of logs, they will be judged `long` and
   demand a 200k window, shrinking the candidate set sharply; conversely, an English request of 50k tokens may still land in `chat`.
4. **Mixed topics**: when one sentence holds both code words and analysis words, the higher score wins, and a tie goes to `code`. If you see
   misclassification, tune the `signal` weights or tighten `quality_band` first; do not add an intent-specific hard routing table — that is
   just the removed routing rules coming back.

After changing the `signal` table or a threshold, run `go test ./internal/core -run 'Intent|Classify'` and use the console's
"Distribution by intent" to confirm that production traffic lands in the expected range.
