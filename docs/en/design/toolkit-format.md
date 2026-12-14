# xylem-skill v1: a single-file, sectioned format for toolkit skills

Status: design settled, reference implementation landed (`internal/skillfile`), not yet wired to the API.
Date: 2026-12-10

## One sentence

One skill = one self-contained file: a JSON header carries the metadata, and the body is cut by `:::section` into sections that can be addressed and hashed on their own. The catalog endpoint lists only the sections; the body is fetched section by section — this is what "load on demand" looks like down at the byte level.

## Why SKILL.md + catalog.json no longer works

Today a skill lives in two places: the body in `toolkit/<name>/SKILL.md`, and the routing metadata (triggers / tier /
domain / actions / tags / sha256) in a separate `toolkit/catalog.json`. Three problems showed up in practice:

1. **Writing twice drifts.** Adding a skill means editing the file and the catalog together, and `scripts/update-catalog-hashes.py`
   exists only to clean up after that. Metadata belongs to the skill; another file should not be restating it.
2. **Delivery is all-or-nothing.** `code-review` is 7158 bytes and `repo-audit` is 7318 bytes, and the whole thing gets
   shoved at the agent. But reviewing a Go change needs only the 2444 bytes of `<Go>`, and reviewing a TS change needs 586 bytes.
3. **One hash for the whole file.** Fix a typo and the whole sha256 changes, invalidating every client cache at once.

The second one is the real pain: `catalog.json` holds a single `sha256` per skill, so the API can only return the whole file.

## Format

```text
--- xylem-skill v1 ---
{
  "name": "code-review",
  "version": "1.2.0",
  "summary": "Review a change and report only what breaks",
  "triggers": ["review", "check"],
  "tier": "work",
  "domain": "coding",
  "actions": ["review"],
  "tags": ["quality"],
  "requires": ["read_file", "git_diff"],
  "verify": "make check",
  "include": ["_shared/quality#tool-discipline"]
}
--- body ---

You review changes. Report findings, not praise.

:::section id=what-to-review title="What to review"
Read the diff first. Then its callers.
:::

:::section id=language-rules--go title="Go (*.go)" when="*.go"
Check error wrapping and defer ordering.
:::

:::section id=output always title="Output format"
One line per finding: file:line — what breaks.
:::
```

Three hard rules:

- **The header is JSON, not YAML.** The repo already has a JSON parser and no YAML dependency; a misspelled field fails loudly
  (`DisallowUnknownFields`), where YAML would ignore it silently — a trigger misspelled `triigers` never matches, and
  that bug costs a week to find.
- **Everything after `--- body ---` runs to the end**, so there is no closing marker to forget, and a truncated file is obvious at a glance.
- **The `:section` fence does not depend on heading level.** It is `:::` rather than `## [id] title`, because the body already contains
  `##` headings and their nesting would be hostage to markdown rules; inside a `:::` fence a `##` is just content.

### Header fields

| Field | Required | Purpose |
|---|---|---|
| `name` | ✅ | Catalog id, `^[a-z0-9][a-z0-9-]*$` |
| `summary` | ✅ | One-line description, used by both the list and routing |
| `tier` | ✅ | `light` (routing / light work) or `work` (real work); the basis for splitting the two model tiers |
| `triggers` | | A hit is worth +3.0 points; written in either language |
| `domain` `actions` `tags` `scope` | | The other routing score dimensions, same meaning as today |
| `version` | | Semver, comparable at import time |
| `requires` | | Tools needed (`read_file`, `git_diff`…); a skill missing a tool should not be selected |
| `verify` | | The command that proves the output is right, so a review need not guess how it was checked |
| `include` | | Pulls a section from another skill, see below |

Section count, byte sizes and hashes are **not written into the header**; they are all derived by parsing the body. That is deliberate: written down they would disagree with the body, and that is exactly how today's drift starts.

### Sections

```text
:::section id=<id> [title="..."] [when="*.go, *.ts"] [always]
body markdown
:::
```

- `id` is required and unique within a skill (a duplicate is a hard error; otherwise `?section=rules` would quietly return the first one).
- `when` is the applicability condition (extension, subcommand). Routing and the importing side both use it to skip sections that
  cannot hit — that is where 7158 bytes become 2444.
- `always` means the section ships no matter which section was requested (output format, discipline clauses).
- **The head (everything before the first `:::` ) always ships with any section**, because it is the skill's premise. Sending one
  section without its premise is the fastest way to get an agent quoting out of context.

Each section hashes on its own as `sha256(id + "\x00" + text)`: editing one section invalidates only that section.

## Load on demand, in three layers

1. **List** (`GET /api/toolkit`): returns only `CatalogEntry`, with `id / title / when /
   bytes / sha256` per section and no body. A skill with 9 sections now adds only a few hundred bytes to the list.
2. **Fetch one section** (`GET /api/toolkit/{name}?section=language-rules--go`): returns the head + that section + every
   `always` section, with that section's ETag; an `If-None-Match` hit answers 304 directly.
3. **Whole file** (`GET /api/toolkit/{name}`): with no parameter it behaves as today, so it stays backward compatible.

`Skill.Select(ids...)` is the implementation of step 2, and its output is clean markdown (the fence markers do not leak out).

## include: kill the duplication

In practice `code-review` and `repo-audit` have four byte-identical sections:

```text
repo-audit#language-rules--default            == code-review#language-rules--default   (406B)
repo-audit#language-rules--go                 == code-review#language-rules--go        (2444B)
repo-audit#language-rules--typescript-javascript == code-review#…                       (586B)
repo-audit#language-rules                    == code-review#language-rules            (100B)
```

3536 bytes of pure duplication in total. `include: ["code-review#language-rules--go"]` keeps one copy and references it from two places.

The syntax is `[source!]skill#section`:

```text
code-review#language-rules--go                  same directory
xylem-toolkit!code-review#language-rules--go    another repo / source
https://git.example/r.git!code-review#go        URL written out
```

`!` was picked as the source separator because it cannot appear in a skill name, a section id or a git URL — a mistake in any
part produces no ambiguity. Parsing only validates the syntax; fetching the content is the `Resolver`'s job (`Resolve(source, skill)`),
so where the bytes come from is the caller's business and the format layer holds no network code. That is how cross-repo include works.

Expansion rules (`Skill.Expand`):

- Expand one level only, never recursively — the referenced skill's own `include` is not followed, so a cycle cannot occur.
- An expanded section is marked `Derived`, and `Render` refuses to write it back to a file; it is also marked `Source`, so its origin can be traced.
- Same id already present with the same content → skip; different content → error, never a silent overwrite.
- A reference to itself → error.

## Migration status

`toolkit/` in the repo has migrated as a whole: `catalog.json` plus 8 `<name>/SKILL.md` files are gone,
replaced by 8 `<name>.xskill` files (64 sections, 33520 B → 39006 B; the +16% is the cost of fences and header
metadata). `toolkit/router/` (holding the routing template with its `{{catalog}}` placeholder) and `toolkit/scripts/`
are not skills and were never in the catalog, so they stay as they were.

`xylem toolkit convert <dir> [--write] [--prune]` is the migration entry point: dry run by default, `--write` writes,
`--prune` also deletes the old directories and `catalog.json`. It is idempotent — a file already converted with identical content counts as unchanged.

The `?section=` endpoint is not shipped yet (decided: ship it when there is a need). The format layer already supports it (`Select(ids...)`),
so wire the endpoint when the interface needs it; no file has to change first.

## How it plugs into what exists

Reference implementation: `internal/skillfile` (`Parse` / `Render` / `Validate` / `Select` / `Catalog` /
`ConvertLegacy`), with zero new dependencies.

| Location | Change |
|---|---|
| `internal/core/toolkit.go` | `ToolkitSkill` gains `Sections []SectionRef`; `Body` keeps its meaning |
| `internal/store/toolkit.go` | The table is `SCHEMALESS`, so adding a `sections` field needs no migration |
| `internal/httpapi/toolkit.go` | Wired: the catalog reads `.xskill`, a single record returns rendered markdown, import converts. Pending: `?section=` / `?sections=a,b`, sections in the list, section-level ETag |
| `internal/httpapi/toolkit_rank.go` | Scoring dimensions unchanged; could add "skip sections that cannot hit, per `when`" |
| Import/sync | Wired: prefer `.xskill`; given only `SKILL.md`, go through `ConvertLegacy` and convert before writing |

`ConvertLegacy` is implemented and has run over all 8 skills in the repo; after conversion `Validate` + `Render` + a fresh
`Parse` round-trip identically.

## Measured conversion (`go test ./internal/skillfile -run TestConvertRealToolkit -v`)

```text
lazy-coding   2711B whole | head  257B |  2 sections | largest the-smallest-complete-change 2032B (84%)
code-review   7158B whole | head  234B |  9 sections | largest language-rules--go           2444B (37%)
repo-audit    7318B whole | head  283B |  8 sections | largest language-rules--go           2444B (37%)
debt-harvest  1892B whole | head  202B |  4 sections | largest output-format                 610B (43%)
mutex-check   5639B whole | head  262B | 14 sections | largest output-format                1373B (29%)
debug         3013B whole | head  128B | 10 sections | largest examples                      346B (16%)
test-write    3011B whole | head  104B |  9 sections | largest output-format                 639B (25%)
doc-write     2778B whole | head  106B |  8 sections | largest the-reader-s-questions        514B (22%)
```

`debug` is the clearest case: a 3013-byte document, and fetching one section (128B of premise + the largest 346B section) takes only 474 bytes, an 84% saving.
`lazy-coding` has just two sections and its largest is 84% of the file, so section fetching barely helps on a skill that short — the format
does not pretend every skill gains 5x.

## Explicitly not doing

- **Multi-file skill packages.** `GET /api/toolkit/{name}` returns one thing; supporting files and directories would only make import,
  hashing and sync more complex. Put an attachment in a section body.
- **Exact token counting.** `Tokens` is a 4-chars-per-token estimate. Exact counting pins you to one model,
  and a skill has to serve several vendors.
- **Recursive include.** One level is enough; two or more means handling cycles, order and override (which one wins?), and the payoff is not worth that complexity.
- **Turning `when` into automatic execution.** It is a hint only; routing is still decided by the deterministic scoring in `toolkit_rank.go`.

## Decisions (already carried out)

1. **`toolkit/` migrated to `.xskill` as a whole** — done. What you see in the repo is the format itself, and nothing converts at runtime.
   `SKILL.md` is accepted only at the import entry (`POST /api/toolkit/import`), converted to `.xskill` before it is written,
   so the catalog only ever has one shape.
2. **`?section=` does not ship yet** — the format and `Select` are in place, and the endpoint gets wired when needed. The console need not build a section tree first.
3. **`include` works across repos** — syntax `[source!]skill#section`, content fetched through the `Resolver` interface,
   no network code in the format layer; one level only, not recursive.
