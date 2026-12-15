# superagent design notes v0.1 (P0: get it working for myself first)

> In one line: **an agent orchestration product built on xylem-gateway — an agent never holds a vendor key, only a gateway token.**

Status: draft, for review. This doc deliberately keeps phase one as small as possible: **first make it run on this machine and use it every day**, then talk about orchestration and collaboration.

---

## 1. The wedge (why build this)

The orchestration layer is not short of products: Orca and Multica both dispatch work, run boards, and drive multiple agents. Their shared structural burden is that **every vendor's key and base url has to be configured per machine and per agent**; changing a model means editing a pile of them, and Multica also needs docker/helm self-hosting.

The gateway has already absorbed this: configure once, every agent talks to the same endpoint, and quotas, audit, cost attribution and failover come along with it.

So the difference is not "tight integration". It is this line:

> **Agents do not hold provider credentials.** An agent gets only a scoped token issued by the gateway: a limited model set, a quota, an expiry, auditable, revocable.

Consequences (this is also the product story):
- No spreading keys around at install time; after `init` it runs
- Switching vendor does not touch agents, only the gateway config
- Cost is attributed per agent by nature (one source per token)
- Offboarding/retiring an agent = revoke a token, not collect a pile of keys

---

## 2. P0 does exactly this one thing (usable every day, by me)

**One command starts a working agent on this machine, with no vendor key filled in anywhere.**

The shape:

```bash
xylem agent init          # writes ~/.xylem/agent.yaml (gateway address + token only, no vendor keys)
xylem agent run "<task>"  # create a session in that directory, run the task, produce changes + a report
xylem agent resume        # resume from the last session
```

P0 must satisfy:

| Item | Requirement |
|---|---|
| Credentials | **zero vendor keys** in the config file; the agent only knows the gateway |
| Execution unit | reuse heron (as a CLI or as a library, either works for now); do not build our own loop |
| Session | persisted locally (jsonl/sqlite), supports `resume`, events can be `tail`ed |
| Tools | bash + file read/write + patch is enough to change code |
| Delivery | on a real repository: read an issue → change code → run tests → produce a diff |
| Observability | a local trace file: every step's action, token spend, elapsed time |
| Users | **one machine, one user, you** |

Acceptance (run it for a week):
1. From a clean install to running: **≤ 10 minutes, 0 vendor keys**
2. Real tasks: at least 10 real changes within a week, with the success rate on record
3. Interrupt recovery: after Ctrl-C at any step, `resume` picks up where it stopped
4. Visible cost: tokens and cost per task on one queryable line

---

## 3. Explicitly out of scope for P0

- Multi-user / login / permission model
- Web UI, boards, state transitions
- Remote machines, cross-machine scheduling, container orchestration
- A message bus / negotiation protocol between agents
- Approval-flow UI (P0 is at most a y/N in the terminal)
- Model evaluation and benchmark platforms
- Replacing Orca: P0 serves only your machine

None of this is built so that P0 can run within two weeks. Letting any one item in early pushes back "use it myself first".

---

## 4. A staged roadmap (driven by need, not by architecture)

**P1 — multi-agent collaboration (build it when one agent feels insufficient)**
- Split roles into plan / code / review, sharing one gateway
- Write lock per repository: only one agent writes at a time, the rest are read-only
- Approval gate: destructive actions (rm, push --force, CI changes) ask y/N in the terminal

**P2 — hand it to someone else**
- Session event streams can be replayed (resume from any cursor after a crash)
- Stronger sandboxing (a separate workspace/container per task)
- Quota and cost shown per agent
- Multi-machine access (the agent runs on the execution host and only connects to the gateway)

**P3 — fill in orchestration (the original nayuta problem)**
- Subtask dispatch, dependencies, retry on failure
- Chaining traces across agents
- Extract a runtime only after P1/P2 actually surface the need; do not design it up front

---

## 5. Three hard constraints (hold them from P0; cheapest then)

1. **Keys never enter the agent**: any `api_key`/`sk-` in an agent config is a bug (validate at startup and fail)
2. **Execution is auditable**: one trace line per action (who, which session, what command, result code); in P0 that is just a local jsonl
3. **State is recoverable**: session state lives on disk, not only in memory; `resume` is a P0 feature, not an optimization

The rest (sandbox, approval, multi-tenancy) may be rough in P0, but leave the interfaces in place.

---

## 6. Relation to Orca

Direct competition, and that has to be admitted. The question P0 must answer is: "why would I use this instead of carrying on with Orca?"

The only answer available today is: **zero keys + one endpoint**. Orca configures a provider per bot, so changing models means editing each one. That makes the install experience and the change-model experience P0's winning edge; do not compare anything else yet.

If, once P0 is done, you still reach for Orca day to day, then the direction should change (for example, retreat to being only Orca's model and key layer) rather than keep adding features.

---

## 7. Open questions (to settle in review)

1. Is the P0 agent a `xylem` subcommand, or a separate `superagent` binary? (Suggestion: subcommand, zero install cost)
2. Does heron get imported as a library in P0, or called as a CLI first? (Suggestion: CLI first; make it a library when P1 needs multiple agents)
3. Does the gateway have scoped tokens today? If not, P0 uses a single token plus a local convention, and P1 subdivides it
4. Session storage format (jsonl vs sqlite) — P0 leans jsonl: readable and greppable
