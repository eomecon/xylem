# PRD: xylem-gateway Smart Toolkit and Semantic Routing

## One sentence

Keep a standalone toolkit repository (skills + MCP) on the gateway, route intent with a light model, and pick the skill and the work model automatically, so any agent that connects gets "lazy senior dev" grade coding ability without installing a plugin per agent.

## Who uses it, and typical scenarios

### Scenario 1: Codex CLI user

```text
$ codex exec "review this PR"

[inside the gateway]
1. Light model (router skill) decides: intent = review, a work model is needed
2. Work model assignment: claude-opus-4.5 (available) or deepseek-r1 (cooling down, fallback)
3. Pull the ponytail-review skill into context
4. Run the review, return the result

[what the user sees]
An ordinary review result, nothing unusual
```

### Scenario 2: every work model is cooling down

```text
$ codex exec "review this PR"

[inside the gateway]
1. Router decides: intent = review
2. Every work model is cooling down → fall back to a light model
3. Return the result with a fallback flag

[what the user sees]
⚠️ Work models are cooling down; a light model is answering instead (quality may drop)

[the review result, shorter than usual]
```

### Scenario 3: a new agent connects

```text
Any agent that supports SKILL.md (Claude Code, Cursor, Windsurf...)
→ set the gateway URL
→ pull the toolkit catalog at startup
→ get every skill, with no plugin to install
```

## Scope (in)

### F1 Toolkit repository storage

A standalone repo, `xylem-toolkit`, laid out like this:

```text
toolkit/
├── router/
│   └── SKILL.md          # intent routing skill (always resident)
├── ponytail/
│   ├── SKILL.md          # main skill (lazy senior dev)
│   ├── review/
│   │   └── SKILL.md      # PR/diff review
│   ├── audit/
│   │   └── SKILL.md      # whole-repo audit
│   └── debt/
│       └── SKILL.md      # shortcut: comment harvesting
└── mcp/
    └── ...               # MCP servers (extended later)
```

**Acceptance criteria**:
- The repo clones on its own and is versioned on its own
- One directory per skill, each holding a complete SKILL.md (frontmatter + body)
- The router skill carries the intent → skill → model tier mapping table

### F2 Gateway API

**F2.1 Toolkit catalog**

```text
GET /api/toolkit
→ {
    "version": "1.0.0",
    "skills": [
      {"name": "router", "description": "...", "tier": "light"},
      {"name": "ponytail", "description": "...", "tier": "work"},
      {"name": "ponytail-review", "description": "...", "tier": "work"},
      ...
    ]
  }
```

**F2.2 Skill content**

```text
GET /api/toolkit/{name}
→ the full SKILL.md content (frontmatter included)
```

**F2.3 Semantic routing**

```text
POST /api/route
{"input": "review this PR", "context": {"repo": "xylem-gateway"}}
→ {
    "skill": "ponytail-review",
    "model_tier": "work",
    "model": "claude-opus-4.5",
    "fallback": false
  }
```

**Acceptance criteria**:
- All three endpoints return correct JSON
- `/api/route` answers within 100ms (light model local or cached)
- Skill content matches the files in the repo

### F3 Semantic routing (the router skill)

router is an always-resident light skill. It:
1. Reads the user input
2. Decides the intent (write code / review / audit / simple question / ...)
3. Returns the matching skill name and model tier

**Intent mapping table** (embedded in router's SKILL.md):

| User intent | Skill | Model tier |
|---------|------|---------|
| Write / change / refactor code | ponytail | work |
| Review a PR/diff | ponytail-review | work |
| Audit the whole repo | ponytail-audit | work |
| Harvest shortcut comments | ponytail-debt | work |
| Simple question / chat | none | light |
| Unclear intent | none | light |

**Acceptance criteria**:
- 20 test inputs, intent accuracy ≥ 90%
- On a miss, return `none` + `light` instead of dispatching work blindly

### F4 Model tiers and cooldown

Two tiers of model config:

```json
{
  "models": {
    "light": ["haiku", "gpt-4o-mini", "local-7b"],
    "work": {
      "coding": ["codex", "claude-sonnet-4", "gpt-4o"],
      "reasoning": ["claude-opus-4.5", "o1", "deepseek-r1"]
    }
  }
}
```

**Fallback rules**:
1. Assign the first available model in the same tier
2. Whole tier cooling down → fall back to the light tier
3. light tier also fully cooling down → return 503

**Fallback flag**:

```json
{
  "model": "haiku",
  "x_fallback": true,
  "x_fallback_reason": "work models cooling down",
  "x_preferred_tier": "work"
}
```

**Acceptance criteria**:
- A model in cooldown is never assigned
- A fallback returns `x_fallback: true`
- A fallback response body opens with `⚠️` warning text

### F5 Agent integration

Agent-side config (Codex as the example):

```toml
# ~/.codex/config.toml
[model_providers.xylem]
base_url = "http://127.0.0.1:10178/v1"
wire_api = "responses"

# New: toolkit config
[toolkit]
url = "http://127.0.0.1:10178/api/toolkit"
auto_load = true  # pull the catalog at startup
```

**Acceptance criteria**:
- The agent pulls the toolkit catalog at startup
- When the input matches a skill, load and inject it automatically
- With no match, go to the model as before and inject nothing extra

## Scope (out)

- **No machine-learned intent classifier**: use a prompt-based router (light model + mapping table), and train no classifier
- **No hot reload of skills**: a skill update needs the agent to pull again; nothing is pushed into a running agent
- **No dynamic loading of MCP servers**: MCP servers are declared in the toolkit repo and the agent starts them itself
- **No per-user skill customization**: every user shares one toolkit; users cannot upload private skills
- **No skill version pinning**: the agent always pulls the latest, so there is no pinning to something like `v1.0.0`

## Judgment rules

### Intent accuracy

Test set: 20 inputs covering every intent, each labeled by hand with the right answer.

| Input | Expected skill | Expected tier |
|------|---------|---------|
| "write me a date picker" | ponytail | work |
| "review this PR" | ponytail-review | work |
| "how is the code quality in this repo" | ponytail-audit | work |
| "what's the weather today" | none | light |
| ... | ... | ... |

Pass rate = correct / total; ≥ 90% passes.

### Fallback judgment

- When every work model is cooling down, the response must carry `x_fallback: true`
- A fallback response must open with `⚠️`
- The `model` field of a fallback response must be a light tier model

### Cooldown priority

1. Within a tier, assign in configured order
2. Whole tier cooling down → fall back
3. Fallback tier also cooling down → 503

There is no case where a model in cooldown is skipped and the request drops straight to fallback.

## Dependencies and open items

| Dependency | Status | Note |
|------|------|------|
| xylem-gateway cooldown mechanism | ✅ In place | v2.4.0+ |
| SKILL.md format standard | ✅ In place | Shared by Hermes / Claude Code |
| Toolkit repository | Open | Needs a `xylem-toolkit` repo |
| Agent-side plugin | Open | Codex / Claude Code must support pulling skills from a URL |

## Handoff to the next person

1. Create the `xylem-toolkit` repo and fill in the Ponytail skills per the F1 layout
2. Implement the three F2 API endpoints in xylem-gateway
3. Write router's SKILL.md, with the intent mapping table
4. Implement the F4 model tier config and the fallback logic
5. Verify the F5 integration flow in Codex or Claude Code

## Change log

- **v1.0** (2026-12-08): First version
