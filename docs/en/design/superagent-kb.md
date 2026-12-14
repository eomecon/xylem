# superagent knowledge base P0.5: norms, decisions, lessons

> The goal is not "retrieval works" but **getting every agent and every person to write code in one style**.
> Unrelated to the ops knowledge base: it reuses none of the libraries or corpus from `ops/kb`, only the substrate (the SurrealDB instance, bge-small-zh embeddings, RRF fusion parameters).

Status: draft, reviewed alongside `superagent-p0.md` (Issue #23 / PR #24).

---

## 1. The problem

Once the orchestration layer can run tasks, a second problem shows up at once: **every agent writes code in a different style**. Norms kept in a wiki go unread, norms kept in a prompt drift, and catching them in review comes too late.

So the knowledge base is **context supply at execution time**, not a docs site for people to search.

---

## 2. Three kinds of content, three channels (the most important section here)

Dropping norms into vector retrieval too is the most common way to fail: the agent does not think to look, and even when it looks, the norm may rank low.

| Type | Content | How it reaches the agent | Budget |
|---|---|---|---|
| **norm** | Naming, error handling, directory layout, dependency boundaries, logging rules | **injected in full on every task** (no retrieval) | ≤ 3k tokens |
| **adr** | Why we did it this way (choices, architecture, trade-offs) | retrieved on demand | top 5 |
| **lesson** | Traps we hit, incident conclusions, tuning notes | retrieved on demand | top 5 |

Hard rules:
- When norms blow the budget, **that means the norms are too long**: split them, do not shrink the injection
- If retrieval finds nothing, inject nothing; never "stuff a few entries in as a fallback"
- Write every injection into the trace, so afterwards we can answer "why was it written this way"

---

## 3. Git is the single source of truth; the KB only indexes

All text lives in `docs/kb/` inside the repository. The KB only builds and distributes an index; it **never writes back, and content that exists only in the KB is not allowed**.

```text
docs/kb/
  norms/      NORM-001-*.md  NORM-002-*.md
  adr/        ADR-001-*.md
  lessons/    LSN-001-*.md
```

The reason: otherwise, six months later you get "the KB says A, the repo says B" and nobody knows which one is right. An index can be rebuilt; the truth cannot be recreated.

### Front matter (every field required)

```yaml
---
id: NORM-002
type: norm | adr | lesson
scope: global | proj/xylem-gateway
status: draft | active | deprecated
owner: e
updated: 2026-12-09
applies_to: ["**/*.go"]        # optional, used by norms
enforced_by: lint:revive/xxx    # optional, see section 5
---
```

`id` is not decoration: review must be able to say "this violates NORM-002", an agent must be able to cite it, and stats must be able to group by it. **A norm without an ID is not a norm.**

`status` has exactly three values: `draft` (not thought through yet / no check in place), `active` (in force, citable), `deprecated` (retired; retrieval skips it by default, but it keeps its links for traceability).

---

## 4. Tool interface (MCP)

```text
kb.norms(project)                 -> full text of every active norm in that scope (trimmed to budget)
kb.search(q, scope, type?, k=5)   -> ADR/lesson entries: id, title, snippet, source path
kb.get(id)                        -> full text of a single entry (for following citations)
```

There is deliberately **no** `kb.write`: writes go through git commits, not the tool. P0 does not capture lessons automatically.

Responses always carry `id` + `path` + `updated`, so an agent can write "based on ADR-007" in its report.

---

## 5. Every norm must land on a check

A knowledge base alone will not give you "one style". If norms never land on a check, they rot within three months. Every `active` norm must map to at least one enforceable item:

| Enforcement form | Example |
|---|---|
| lint / CI rule | a `revive` rule, `golangci-lint` config, a custom check script |
| review checklist | one entry under `docs/kb/checklists/`, ticked in the PR template |
| code template / scaffold | the skeleton `xylem new` generates must comply |

A norm that cannot do this can only be `draft`. **Drafts are allowed; `active` norms that do nothing are not.**

---

## 6. Indexing pipeline (same substrate, separate database)

- Storage: the same SurrealDB instance, **a separate database** `superagent_kb` (no reuse of `ops/kb`)
- Chunking: split on markdown H2/H3, with the heading prepended to the chunk text
- Vectors: `BAAI/bge-small-zh-v1.5` (512 dims, ONNX CPU); prefix queries with the bge instruction
- Keywords: BM25 ngram(2,4) over identifiers (Chinese word segmentation is useless for code identifiers)
- Fusion: RRF with k=60, w=0.5 (reusing validated parameters)
- Incremental: triggered per git commit, rebuilding only the chunks of changed files; a deletion invalidates the entry (`status: deprecated` keeps the record)
- Tables: `kb_doc{id,type,scope,status,owner,updated,path}`, `kb_chunk{doc,heading,text,embedding,tokens}`

**Code itself does not go into this database.** Locate code with ripgrep plus a symbol index (ctags/LSP); that is precise, fast, and keeps no embeddings to maintain. Vectors hold semantic-layer content only.

---

## 7. Acceptance (hard metrics)

1. **Zero-hint test**: tell the agent nothing about the norms, have it open a PR in `xylem-gateway`, then count how many `active` norm IDs its changes match (target: at least 3 hits and no violations)
2. **Norms are enforceable**: turn 3 norms into lint/checklist entries that run before commit and block violations
3. **Retrieval quality**: 10 real questions ("why does the gateway skip reranking", "which fields should a log line carry"), hit@3 ≥ 8/10
4. **Injection cost**: norms injected per task ≤ 3k tokens, verifiable from the trace
5. **Single source of truth**: sample 5 norms at random; the KB content matches the in-repo files word for word

---

## 8. Explicitly out of scope for P0.5

- Automatic ingestion (wiki / web pages / chat logs) — the corpus must be curated by hand
- LLMs automatically distilling "what I learned this time" — more noise than value; revisit once norms are stable
- A code symbol index / AST search
- Multi-user permissions, private vs public visibility
- Cross-project recommendations ("how do other projects do it")
- Automatic rewriting or merging of norms

---

## 9. Relation to other parts

| Part | Relation |
|---|---|
| `toolkit` | The capability catalog (which skill to load); the KB is **state**, registered in the catalog as a built-in MCP server, not written as a skill |
| `gateway` | Model routing only; it carries no storage |
| `memory` (next stage) | The KB is shared project knowledge; memory is the agent's own facts and preferences, partitioned per agent/user and forgettable. The two schemas are independent |
| `ops/kb` | Unrelated. Only the embedding model and fusion parameters are shared |
