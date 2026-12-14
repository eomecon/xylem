# Tiered cooldown for unavailable models

This document is the **source of truth** for the design. It exists because of something real: once a
vendor's API key has expired, every single request to that vendor gets retried — failing every time,
slowing down every round — and **nothing ever marks it "don't try for now"**.

## The symptom

Upstream returns:

```text
upstream error: {"error":{"message":"This API key has expired, please set a valid time window"}}
```

That error **holds for every subsequent request**, because the key will not heal itself. But the gateway's health stats
only push its error rate up → `preferHealthy` sorts it behind the other models from the same vendor → **every request still
tries it first** → fails → and only then gets to one that works. Every round pays for one extra failure, for nothing.

The request trace doesn't show it: the trace records the **final result** (the one after the fallback succeeded), and which
vendor that middle hop tried and lost is not in the ledger. So "there is always one invisible model that keeps failing" is
completely invisible on the stats page — all you notice is that "it's slow sometimes".

## What already exists, and what's missing

Look at what's there first, so the design doesn't duplicate it:

| Exists | What it does | Level | Character |
|---|---|---|---|
| `HealthStats` | cumulative error rate | provider/model | reorders only, never drops |
| `preferHealthy` | puts models with error rate >15% last | within a provider | **tried every time**, just later in the order |
| `accountCooldown` | 60s cooldown after a key fails | provider/account | one flat 60s, no tiers |
| `markAccountSuccess` | clears the cooldown on success | provider/account | clears, and it is tried **immediately** again |

What's missing is a cooldown at the model level, one that **escalates with consecutive failures and de-escalates on
recovery**:

1. **Error rate can only reorder, it cannot block**. The `isHealthy` comment says it plainly: "It only ever REORDERS
   candidates. A caller must not use it to drop the last option". That is right on its own terms
   (when everything is down the error has to pass through; you must not report "no available models"), but the side
   effect is that a model that is definitely broken gets tried once every time.
2. **Account cooldown and model failure are two different things, and today they're tangled**. Key expired → every
   model of that provider pays for the same key failing on every request; one model returning 5xx → **all** accounts of
   that provider go into cooldown. The two need separating.
3. **Tiers**: the account cooldown is a single 60s, and clearing it clears everything. The model level should
   **escalate on consecutive failures and de-escalate on consecutive recovery**.
4. **Rate-limit recovery times are thrown away**. A 429 upstream often carries `Retry-After` or writes the recovery
   time into the error body, and right now that is simply dropped.

## Design: model-level tiered cooldown

Add a piece of state, a peer of `healthStats`, that tracks "can this model be tried **right now**":

```go
type modelCooldown struct {
    until        time.Time // don't try before this moment
    level        int       // which tier of the cooldown ladder
    streak       int       // current run of failures/recoveries (decides up or down)
    hardReason   string    // hard error reason such as 401/403/429 (drives the console's "unavailable" mark)
}
```

The key is `"provider/model"`, the same key space as `healthStats`.

### Ladder

Consecutive failures escalate, consecutive recoveries de-escalate. **The tier follows the run of consecutive failures, not
the error rate**.

```go
// Default ladder in seconds: 1st consecutive failure 60s, 2nd 300s, 3rd 600s,
// 4th 1800s, 5th 3600s, 6th 5400s, capped at 7200s from the 7th on.
var cooldownSteps = []time.Duration{60, 300, 600, 1800, 3600, 5400, 7200}
```

Escalation conditions (**OR** — any one of them moves it up a tier):

- **Consecutive failures**: the same model fails ≥ 3 times in a row (a successful fallback doesn't count) → up one tier
- **Persistently high error rate**: that model's error rate ≥ 30% with ≥ 10 samples → up one tier (catches the ones that
  aren't broken every time but are broken often)
- **Hard error**: 429 / 401 / 403 → up one tier straight away (rate-limit and permission errors don't heal themselves)

De-escalation conditions (**OR** — any one of them moves it down a tier):

- **Consecutive recovery**: the same model succeeds ≥ 3 times in a row → down one tier
- **Error rate falling back**: error rate ≤ 10% with ≥ 10 samples → down one tier

**Only a run escalates**. Any success in between zeroes the streak and returns it to the base tier — that's the
"settled down, so come back" mechanism, and it stops one flaky failure from marking a model unavailable forever.

### Hard errors and Retry-After

429 deserves its own handling: it carries an explicit recovery signal. When upstream returns a `Retry-After` header, or
writes the recovery time into the error body (`"retry_after": 30`, `"resets_at": "..."`), **take that time as `until`
directly and skip the ladder**. The reasoning: the ladder is a guess, and what upstream tells you is accurate.

```go
// inside updateCooldown
if retryAfter := extractRetryAfter(err); retryAfter > 0 {
    c.until = now.Add(retryAfter)
    c.level = currentLevel()       // no escalation; treat what upstream said as fact
    return
}
```

401/403 (expired key, insufficient permission) also escalate straight away, but do **not** trust a recovery time — that
kind of error has no "wait a bit and it's fine" property; it waits for the user to swap the key.

### How candidate selection uses it

The cooldown check hooks into `preferHealthy` (which already does the health reordering; cooldown ordering is the next
layer of the same job). Within one provider, candidates split **four ways**, with cooldown ahead of health: cooling means
definitely unavailable right now, whereas degraded can still answer:

```text
healthyReady → degradedReady → healthyCooling → degradedCooling
```

```go
for _, name := range seenProviders {
    group := byProvider[name]
    healthy, degraded := splitByHealth(group)      // existing logic
    readyH, coolingH := splitByCooldown(healthy)   // new
    readyD, coolingD := splitByCooldown(degraded)  // new

    out = append(out, readyH...)
    out = append(out, readyD...)
    out = append(out, coolingH...)
    out = append(out, coolingD...)
}
```

`isCoolingDown` is just `now.Before(c.until)`.

**A cooling model stays in the candidate set**, only sorted last. The reasoning is the same as for `isHealthy`: when
**every** candidate is cooling, the error has to pass through as a real upstream error; you must not report "no
available models". That's the same principle as the everyone-down last resort.

### Provider-level cooldown ordering

The four-way split above only works **within one provider**: across providers the candidate order still follows provider
priority, and the failover loop (`HandleWithFallback` / `StreamWithFallback`) walks providers one at a time — it never
used to check cooldown, so "the whole provider is cooling" still meant one hit per request, the 429 pushed `until` out to
`now+7200s` again, and the cooldown never expired.

`cooldownAwareProviderOrder(order []string) []string` in `router_cooldown.go` adds that layer:

- **Providers whose models are all cooling move back**: when every **enabled** model of a provider is cooling, it moves
  behind the ready providers; both groups keep the configured priority order internally (stable — the relative order
  inside each group is not reshuffled).
- **Never drop, never empty the list**: when every provider is cooling, **return the original order**; the request still
  tries the first provider by priority and hands its real upstream error back to the client — not `no available models`.
- **A provider with no models stays where it is**: no models to read means "nothing to cool", which must not be taken
  for "everything is cooling" and used to reorder.
- **An explicit `providerFilter` (`provider:model` or a provider ref) is not reordered**: the user named the provider, so
  try what was named; cross-provider fallback doesn't happen in that case anyway.
- **Locking**: both callers already hold `r.mu.RLock()`; this function only takes `stateMu.RLock()` to read cooldown
  state, so the order is always `mu → stateMu` and it never reaches back for `r.mu` while holding `stateMu`.

Once the cooldown expires, `isCoolingDown` returns false by itself and provider order goes back to normal; no extra
cleanup needed.

### Trace

Right now the ledger records "who won in the end". To see "that one vendor keeps failing", the **failing hop** has to be
recorded too. `RequestLog` gains an optional field:

```go
// Attempts records every hop this request tried, in order, ending with the one used.
// The hops that failed in between are the evidence that retrying happened.
Attempts []Attempt `json:"attempts,omitempty"`

type Attempt struct {
    Provider string `json:"provider"`
    Model    string `json:"model"`
    Status   string `json:"status"` // ok / error / cooling-skipped
    Error    string `json:"error,omitempty"`
    LatencyMs int64 `json:"latency_ms"`
}
```

- An old successful trace carries no `attempts` (backward compatible)
- The console's "recent requests" expands to show each hop; a model skipped during cooldown is marked `cooling-skipped`
- This is exactly where "it retried several times" **becomes visible**

### Console

The "model health" card gains three columns:

| Field | Meaning |
|---|---|
| `healthy` | the existing one: whether the error rate is above 15% |
| `cooldown_until` | cooling until when (a time) |
| `cooldown_level` | which tier (1–7) |
| `hard_reason` | hard error reason ("API key expired" / "rate limited") |

A cooling model is marked in the console with an explicit "unavailable (until HH:MM)" — that is the "mark as
unusable model", kept distinct from "quality dropped but still usable".

**Escalation observability** (these exist to check whether the 30% error-rate threshold is right):

| Metric | What it shows |
|---|---|
| `cooldown_up_total{kind}` | how many escalations per trigger kind (consecutive failures / error rate / hard error) |
| `cooldown_down_total` | de-escalation count |
| `cooldown_level_current` | current tier per model (gauge) |
| `cooldown_skip_total` | requests skipped because of cooldown |

Run it for a while and look: if "error rate ≥30% escalates" almost never fires and everything comes from "consecutive
failures", the threshold is too loose; if "error rate" fires a lot and "consecutive failures" rarely, it's too strict. Let
the data decide, not a hunch.

### Persistence

**Cooldown state must be persisted**, otherwise one restart zeroes every cooldown and the model that was just marked
unavailable gets tried again straight away.

**Where**: not in `stats.jsonl`. The ledger is append-only "what happened"; cooldown is "who to avoid right now". Two
different kinds of data. A file of its own, `~/.xylem/cooldown.json`, written atomically (the same `WriteFileAtomic` as
`config.json`) so a half-written file can't happen.

**When it writes**: on escalation, on de-escalation and on expiry cleanup. Escalation isn't frequent (it takes
consecutive failures), so performance isn't a concern.

**How it comes back after a restart**: on process start, read `cooldown.json`, filter out the already expired entries
(`until` earlier than now), and load the rest into memory. `level` and `streak` are stored too — otherwise the streak
resets on restart, the next escalation starts at tier 1 again, and a model that keeps breaking stays stuck at the 1m tier
forever.

## Where the error signal comes from

How upstream errors are classified decides whether the tier moves, and whether Retry-After is used:

```go
func classifyUpstreamError(err error) (kind errorKind, retryAfter time.Duration) {
    var ue *UpstreamError
    if !errors.As(err, &ue) {
        return errorKindNetwork, 0 // network-layer error
    }
    switch ue.StatusCode {
    case 429:
        return errorKindRateLimit, extractRetryAfter(ue)
    case 401, 403:
        return errorKindAuth, 0 // key expired, insufficient permission
    case 402:
        return errorKindQuota, 0 // unpaid/over quota (some vendors use 402)
    default:
        if ue.StatusCode >= 500 {
            return errorKindUpstream, 0
        }
        return errorKindOther, 0
    }
}
```

`extractRetryAfter` looks first at the HTTP `Retry-After` header (seconds or an HTTP date), then at `retry_after`,
`resets_in`, `reset_at` and similar fields in the error body. **Presence only, never a guess** — if none of them is
there, the ladder applies.

## Relation to the existing three layers

| Layer | What it governs | After a failure | What this design changes |
|---|---|---|---|
| **Account level** `accountCooldown` | one key fails → move to the next key | 60s cooldown | **unchanged** |
| **Model level** (new) | one model keeps failing → don't try it for now | tiered cooldown 1m→…→120m | **new** |
| **Provider level** `providerPriority` | a whole vendor fails → move to the next vendor | existing last-resort order | **unchanged** |

The three layers address the same class of problem at **different granularities**; they don't replace each other. The
model level fills the layer that's missing today.

## Defaults (tunable)

| Parameter | Default | Notes |
|---|---|---|
| ladder | `[60s, 300s, 600s, 1800s, 3600s, 5400s, 7200s]` | 7 tiers (1m/5m/10m/30m/60m/90m/120m), capped at the 7th |
| escalate - consecutive failures | 3 | consecutive failures of the same model |
| escalate - error rate | ≥30% with ≥10 samples | the "broken often" threshold; ship it, watch the metrics, then tune |
| de-escalate - consecutive recovery | 3 | consecutive successes |
| de-escalate - error rate | ≤10% with ≥10 samples | the "settled down" threshold |
| hard errors escalate immediately | 429 / 401 / 403 / 402 | no waiting for samples |
| persistence | `~/.xylem/cooldown.json` | atomic writes, restored on restart |

These live in the `routing.cooldown` config, a peer of `routing.intent`; unset means defaults.

## What this does not do

- **It does not drop models**. A cooling model stays in the candidate set, sorted last, so that with everything down the
  error passes through — the same principle as `isHealthy`.
- **It does not touch the account-level 60s cooldown**. Account level keeps working normally when a model-level failure
  happens.
- **It does not guess rate-limit recovery times**. If upstream gives one, use it; otherwise take the ladder.
- **It does not treat "quality dropped" as "unavailable"**. High latency only sorts a model later; it does not trigger a
  cooldown — only errors do.
- **It does not stuff cooldown state into `stats.jsonl`**. The ledger is "what happened", cooldown is "who to avoid
  now" — stored apart.

## Implementation

Follow the existing package layout and naming style; don't introduce a new top-level concept.

### File layout

```text
internal/core/
├── router_cooldown.go       # new: cooldown state machine (escalate, de-escalate, Retry-After, persistence, provider ordering)
├── router_cooldown_test.go  # new: state-machine unit tests (no network)
├── stats.go                 # RequestLog gains the Attempts field
├── router.go                # preferHealthy four-way split (cooldown ahead of health)
├── registry.go              # RoutingConfig gains the Cooldown field; LoadRegistry restores cooldown state
└── gateway.go               # HandleWithFallback records Attempts
internal/httpapi/
└── handlers.go              # Stats response gains the cooldown snapshot
```

One file, one responsibility: the state machine lives entirely in `router_cooldown.go`; everything else only calls its
public methods.

### Types

`internal/core/router_cooldown.go`:

```go
// modelCooldown is the runtime answer to "can provider/model be tried right now".
// A peer of healthStats, in the same key space ("provider/model").
type modelCooldown struct {
    Until      time.Time `json:"until"`        // don't try before this moment
    Level      int       `json:"level"`        // which cooldown tier (from 0)
    Streak     int       `json:"streak"`       // consecutive failures (positive) or recoveries (negative)
    HardReason string    `json:"hard_reason"`  // description of the 401/403/429/402 cause
}

// The shape persisted to ~/.xylem/cooldown.json.
type cooldownFile struct {
    Version  int                         `json:"version"`
    Cooldown map[string]modelCooldown    `json:"cooldown"`
}
```

`ModelRegistry` gains one field, under the same lock as `healthStats`:

```go
// registry.go, the runtime routing state block
stateMu     sync.RWMutex
rr          map[string]*uint64
rrRouting   *uint64
cooldown    map[string]map[string]time.Time // account level, untouched
healthStats map[string]*HealthStats
modelCooldowns map[string]*modelCooldown    // new: model level
```

### Config

`RoutingConfig` gains a section, a peer of `Intent`, with the zero value meaning defaults:

```go
type RoutingConfig struct {
    Intent   map[string]IntentPolicyConfig `json:"intent,omitempty"`
    Cooldown *CooldownConfig               `json:"cooldown,omitempty"`
}

type CooldownConfig struct {
    // Ladder in seconds; nil means the default [60,300,600,1800,3600,5400,7200].
    Steps []int `json:"steps,omitempty"`
    // Escalation thresholds; 0 means the default.
    StreakUp     int     `json:"streak_up,omitempty"`     // consecutive failures, default 3
    ErrorRateUp  float64 `json:"error_rate_up,omitempty"` // default 0.30
    // De-escalation thresholds; 0 means the default.
    StreakDown   int     `json:"streak_down,omitempty"`   // consecutive recoveries, default 3
    ErrorRateDown float64 `json:"error_rate_down,omitempty"` // default 0.10
    // Minimum sample count for the error-rate thresholds; 0 means the default 10.
    MinSamples int `json:"min_samples,omitempty"`
}
```

### State machine

The core of `router_cooldown.go`, four methods:

```go
// updateCooldown records the result of one attempt and decides up or down.
// Called alongside the existing updateHealth call sites (the four in gateway.go / stream_registry.go).
func (r *ModelRegistry) updateCooldown(provider, model string, err error)

// isCoolingDown reports whether provider/model should be skipped right now.
func (r *ModelRegistry) isCoolingDown(provider, model string) bool

// saveCooldowns atomically writes the current state to cooldownPath().
// Called on escalation, de-escalation and expiry cleanup; a write error only logs.
func (r *ModelRegistry) saveCooldowns() error

// loadCooldowns reads back from cooldownPath() at startup, filtering expired entries.
func (r *ModelRegistry) loadCooldowns()
```

**The updateCooldown logic** (one method takes both directions, so the streak isn't maintained in two places):

```go
func (r *ModelRegistry) updateCooldown(provider, model string, err error) {
    key := provider + "/" + model
    kind, retryAfter := classifyUpstreamError(err)

    r.stateMu.Lock()
    c := r.modelCooldowns[key]
    if c == nil {
        c = &modelCooldown{}
        r.modelCooldowns[key] = c
    }

    if err == nil {
        // Success: consecutive recovery. Streak goes negative; at the threshold, down a tier.
        if c.Streak > 0 { c.Streak = 0 }
        c.Streak--
        if c.Streak <= -cfg.StreakDown && c.Level > 0 {
            c.Level--
            c.Streak = 0
            r.saveCooldownsLocked() // de-escalation is persisted too
        }
        r.stateMu.Unlock()
        return
    }

    // Failure: consecutive failures. Streak goes positive.
    if c.Streak < 0 { c.Streak = 0 }
    c.Streak++

    // 429 with Retry-After: use the time upstream gave, skip the ladder.
    if retryAfter > 0 {
        c.Until = time.Now().Add(retryAfter)
        c.HardReason = kind.String()
        r.stateMu.Unlock()
        r.saveCooldowns()
        return
    }

    // Escalate if any one of: consecutive failures / error rate / hard error.
    shouldUp := c.Streak >= cfg.StreakUp ||
        (kind == errorKindAuth || kind == errorKindRateLimit || kind == errorKindQuota)

    if !shouldUp {
        // Check the error rate too (only with enough samples).
        r.stateMu.Unlock()
        if stats := r.healthSnapshot(key); stats != nil &&
            stats.RequestCount >= int64(cfg.MinSamples) &&
            stats.ErrorRate >= cfg.ErrorRateUp {
            shouldUp = true
        }
        r.stateMu.Lock()
        c = r.modelCooldowns[key] // re-read; it may have changed while unlocked
    }

    if shouldUp {
        steps := cfg.StepsOrDefault()
        if c.Level < len(steps) {
            c.Level++
        }
        c.Until = time.Now().Add(steps[c.Level-1])
        c.Streak = 0 // start counting again after escalating
        c.HardReason = kind.String()
    }
    r.stateMu.Unlock()

    if shouldUp {
        r.saveCooldowns()
    }
}
```

`classifyUpstreamError` has its signature settled in "Where the error signal comes from"; the implementation is
`errors.As(err, &UpstreamError)` plus a switch on the status code.

### Selection: adding the cooldown tier to preferHealthy

`preferHealthy` currently ends with "healthy first, unhealthy after". The cooldown ordering goes inside it, on the same
semantic layer (both say "this model is best avoided right now"), but ranked ahead of health — cooling means definitely
unavailable right now, while degraded can still answer:

```go
// In preferHealthy's for loop, after splitting healthy/degraded,
// split each of them again by cooldown into ready/cooling; the four-way order is
// healthyReady → degradedReady → healthyCooling → degradedCooling
for _, name := range seenProviders {
    group := byProvider[name]
    healthy, degraded := splitByHealth(group)      // existing logic

    readyH, coolingH := splitByCooldown(healthy)   // new
    readyD, coolingD := splitByCooldown(degraded)  // new

    out = append(out, readyH...)
    out = append(out, readyD...)
    out = append(out, coolingH...)
    out = append(out, coolingD...)
}
```

**A cooling model is not dropped**; it sorts behind every ready candidate — with everything down the error passes
through rather than reporting "no available models". That is the same principle as `isHealthy`'s "REORDERS, never drops".

### Trace: the Attempts field

`RequestLog` in `internal/core/stats.go`:

```go
type RequestLog struct {
    // ...existing fields...
    Attempts []Attempt `json:"attempts,omitempty"`
}

type Attempt struct {
    Provider  string `json:"provider"`
    Model     string `json:"model"`
    Status    string `json:"status"` // ok / error / cooling-skipped
    Error     string `json:"error,omitempty"`
    LatencyMs int64  `json:"latency_ms"`
}
```

The loop in `HandleWithFallback` (`gateway.go`) records each hop: the ones tried and failed as `error`, the successful one
as `ok`, ones skipped during cooldown as `cooling-skipped`. The last successful Attempt is the existing `provider`/`model`
field — not recorded twice.

The streaming path (`stream_registry.go`) records the same. Its `RecordStreamRequest` today records only the final
result, and it needs to carry Attempts too.

### Console

The "model health" card gains three columns, fed from the `health` in what `Stats()` returns:

```go
// stats.go, HealthView gains three fields
type HealthView struct {
    Requests  int64   `json:"requests"`
    Errors    int64   `json:"errors"`
    ErrorRate float64 `json:"error_rate"`
    LatencyMs int64   `json:"latency_ms"`
    Healthy   bool    `json:"healthy"`
    // new:
    CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
    CooldownLevel int        `json:"cooldown_level,omitempty"`
    HardReason    string     `json:"hard_reason,omitempty"`
}
```

The console line that reads "models with an error rate above 15% sort behind the healthy models of the same provider
(they are not dropped)" needs one more sentence: "a cooling model is marked 'unavailable (until HH:MM)' and is not
dropped".

### Observability

`StatsSummary` gains a `Cooldown` section, a peer of `ByIntent`:

```go
type CooldownMetrics struct {
    UpByStreak    int64 `json:"up_by_streak"`    // escalations from consecutive failures
    UpByErrorRate int64 `json:"up_by_error_rate"` // escalations from error rate
    UpByHard      int64 `json:"up_by_hard"`      // escalations from hard errors
    Down          int64 `json:"down"`            // de-escalation count
    Skipped       int64 `json:"skipped"`         // requests skipped during cooldown
}
```

These counters accumulate in memory only (like `RequestLog`) and reset on restart — they are throwaway metrics for "is
the threshold about right", not a trace. The console shows one line for them.

### Persistence

`cooldownPath()` goes in `internal/core/registry.go`, the same file as `ConfigDir()`:

```go
// cooldownPath returns where the per-model cooldown state is persisted.
func cooldownPath() string {
    return filepath.Join(ConfigDir(), "cooldown.json")
}
```

**When it writes**: `saveCooldowns()` is called on escalation, on de-escalation and on expiry cleanup. Use
`fsx.WriteFileAtomic(cooldownPath(), data, 0o600)` — the same one as `config.json`, so a half-written file can't happen.

**When it restores**: `LoadRegistry` calls `reg.loadCooldowns()` at the end:

```go
// end of LoadRegistry, after fillModelSpecs
reg.loadCooldowns()
```

`loadCooldowns` reads the file, `json.Unmarshal`s it, filters out entries whose `until` is earlier than now, and puts the
rest into `modelCooldowns`. A missing file is not an error (first run).

**One trap**: `level` and `streak` must be stored together. Otherwise the streak resets on restart, the next escalation
starts at tier 1 again — a model that keeps breaking sits at the 1m tier forever and the 2-hour tiers never come into
play.

### Tests

`router_cooldown_test.go` tests the state machine only, no network:

| Case | Assertion |
|---|---|
| `TestCooldownEscalatesOnStreak` | 3 consecutive failures → level goes 0→1, until ≈ now+60s |
| `TestCooldownEscalatesFurther` | 3 more consecutive failures → level 2, until ≈ now+300s |
| `TestCooldownDeescalatesOnRecovery` | a level-2 model succeeds 3 times in a row → level drops to 1 |
| `TestCooldownDeescalatesStepByStep` | level 3 → 3 recoveries → level 2 → 3 recoveries → level 1 |
| `TestCooldownNotPermanent` | a level-7 (capped) model can drop back to 0 after recovering |
| `TestRetryAfterOverridesSteps` | 429 + Retry-After: 90 → until = now+90s, ladder skipped |
| `TestAuthErrorEscalatesImmediately` | one 401 → escalates at once, no waiting for 3 |
| `TestSuccessResetsStreak` | 2 consecutive failures then 1 success → streak zeroed, no escalation |
| `TestCooldownPersistence` | write, reload, level/streak/until all still there |
| `TestLoadCooldownsSkipsExpired` | an expired `until` in the file is filtered out on load |
| `TestIsCoolingDown` | until in the future → true; until in the past → false |

The existing `preferHealthy` cases in `router_health_test.go` need one more: a cooling model sorts behind the unhealthy
models but stays in the candidate set.

### Order of changes

1. `router_cooldown.go` + types + state machine + unit tests (pure logic, land it first)
2. `RoutingConfig.Cooldown` + the field in `registry.go` and `loadCooldowns` (config layer)
3. `preferHealthy` gains the cooldown ordering (the minimum change for selection); wire
   `cooldownAwareProviderOrder` into the provider attempt order in `HandleWithFallback` / `StreamWithFallback` (keep the
   original order when everything is cooling)
4. `gateway.go` / `stream_registry.go` record Attempts (trace)
5. `HealthView` + `StatsSummary.Cooldown` in `stats.go` (console data)
6. the console frontend gains the three columns (`internal/web/public/index.html`)

Get `make check` green at each step before moving on.

## One sentence

Add a cooldown at the model level that **escalates and also de-escalates**: 1m→5m→10m→30m→60m→90m→120m on
consecutive failures, back down on consecutive recovery; a 429 with `Retry-After` uses it directly; a cooling model is
not dropped, only sorted later, so that with everything down the error passes through. State lives in `cooldown.json`
and survives a restart. The request trace records every hop, so that "the broken model that keeps getting retried"
becomes visible.
