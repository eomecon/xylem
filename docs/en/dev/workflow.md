# Development workflow: issue → branch → PR → merge → release

This document is the **normative source** for the process. `AGENTS.md` and skills point at it instead of repeating the details.

One-page cheat sheet (you only need to show up three times): [for-owner.md](./for-owner.md)

## Why manage work with issues and PRs

What goes wrong when you commit straight to `main`:

- **No link to the motivation.** A commit says what changed, never why it had to happen now. Six months
  later all you can do is guess intent from the diff.
- **Changes get welded into one line.** Three unrelated changes crowd into a single commit chain, so
  rolling back any one of them drags the others along.
- **No review point.** Other people (and future you) see only the end result, never how it was reached.
- **Long jobs have no landing spot.** Work like "rewrite the protocol layer" stops halfway, and the
  repository shows no progress.

An issue records **what needs solving**, a PR records **how it was solved and how it was verified**, a commit records **what each step changed**. Three layers, one job each, none standing in for another.

## What a one-person project looks like

This repository is essentially maintained by e as a solo project, so the process is designed to **run with one person** — the reviewer slot is filled by "read your own diff + CI as the backstop", not by someone else's approval:

| Step | Who |
|---|---|
| Open the issue | You say what needs doing, I open it |
| Claim the issue | I comment on the issue claiming it and write the implementation plan |
| Write code | On a branch, commit granularity per the AGENTS.md rules |
| Self-review | I read my own diff before opening the PR (checklist below) |
| Open the PR | I do, with motivation, verification and blast radius spelled out |
| CI | GitHub Actions as the backstop (only the deterministic layer, see below) |
| Merge | I merge after you confirm (squash or merge, stated in the PR description) |
| Release | A separate step, see `docs/dev/release.md` |

**Work moves without you in the daily loop** — only three places need your decision: scoping an issue, merging a PR, releasing. Everything else I run per this document.

## Issue

### When to open one

- It is a **bounded** piece of work: one protocol behavior, one config key, one bug, one refactor
- The result can be **signed off**: you can say what will be different once it is done
- The work takes more than one commit to describe

Not worth an issue: a typo, an obvious slip, pure doc polish — one commit through the PR flow is enough (say "no linked issue" in the PR description).

### Shape of an issue

```markdown
## Symptom
What the user (or the system) sees. How to reproduce it right now.

## Expectation
What will be different once it is done. It must be verifiable — "more robust" is not an
expectation, "returns 502 instead of 500 after three failed retries" is.

## Scope
- What is in
- What is explicitly out

## Acceptance
- [ ] Behavior observable from outside
- [ ] Where the regression test lives
```

**Keep symptom and expectation apart**, because the symptom of a bug and its fix are usually not the same thing — the symptom is
the user's view, the expectation is the behavior's.

**Scope must include what is explicitly out.** That paragraph is the most valuable part of an issue: it blocks scope creep,
and it tells later readers that something was left out on purpose rather than by accident.

### Issue labels

Labels reuse the set already in `.github/release.yml` (`feature` `bug` `refactor` `ci` `build`
`docs` `chore`), so release-time auto-classification picks them up with no second mapping. Two more for the process:

| Label | Meaning |
|---|---|
| `feature` / `bug` / `refactor` | Same names as the `.github/release.yml` categories, classified automatically at release |
| `ci` / `build` / `docs` / `chore` | Same as above |
| `needs-design` | The approach is not settled; discuss it first |
| `skip-changelog` | Stays out of CHANGELOG (aligned with the release.yml exclusion list) |

`needs-design` is deliberate: some work goes wrong if you code it straight away, so open an issue and settle the approach first.
Do not invent labels — a hand-made label falls into "other changes" in release-time auto-classification.

### Issue lifecycle

```text
open → (claim comment) → in progress → (PR linked) → closed
```

- **Claiming**: I comment on the issue with how I plan to do it and which files it touches. The point is that you know
  where I am heading and can correct course before work starts.
- **Closing**: the merge closes it automatically (`Closes #N`). If the scope has to change halfway through,
  edit the issue rather than quietly widening the change.

## Branch

### Naming

```text
<type>/<short-hyphenated-description>
```

The type matches the commit type: `feat/` `fix/` `refactor/` `docs/` `ci/` `chore/`.

Example: `fix/stream-first-token-latency`, `feat/agent-in-container-e2e`

**One issue, one branch.** Two cases warrant a new branch: a new issue; or the current issue's scope
changed — say so on the issue, then cut a new branch rather than stuffing two things into one.

### Commits on a branch

Follow the AGENTS.md commit rules: **one commit, one reason to roll back**. Two unrelated things never share
a commit.

**A PR title takes the title of the branch's first commit** (or whichever commit fits the topic best) — a PR title is
written for humans to read, not for machines to parse.

## Pull Request

### When to open one

Open it once the branch reaches a state you can look at as a whole — it does not have to be perfect; one of a PR's jobs is
to expose the direction early. **But you must read it yourself before merging.**

### Title and description

```markdown
## What changed
One sentence. Closes issue #N.

## Why
What the diff cannot show: what was wrong, what the root cause was, why this fix and not that one.

## How it was verified
What you actually ran and what it printed. Numbers required (ms, row counts, version).

## Blast radius
- Behavior changes (user-visible)
- Config changes (fields added or renamed)
- Incompatible changes (if there are none, say "none" explicitly)

Closes #N
```

**"How it was verified" needs real output**, not "tested". Write `first frame 2006ms, whole answer
2609ms`, not "I tested it". This is the same rule as "quantitative claims carry evidence" in AGENTS.md.

**"Incompatible changes" under blast radius must say yes or no explicitly** — leaving it out makes the reviewer think you forgot.

### CHANGELOG entries travel with the feature PR

**Write the entry into the `[Unreleased]` section of `CHANGELOG.md` before the feature PR merges** (both the Chinese and the English copy).
At release time all you do is rename `[Unreleased]` to a version section; you write no content.

Why in the feature PR and not in a batch at release time:

- **Reconstructing at release time loses detail.** A few PRs later, numbers such as whether the ladder has 7 tiers or 4, or how many consecutive escalations there were,
  can only be recovered by digging through diffs or copying PR titles. The entry degrades into a restatement of its title.
- **Writing the version section directly in a feature PR is wrong.** The version number is not decided yet (it comes from the three-part rules in
  `release.md`), so a hard-coded number can disagree with what those rules finally produce.
- **The `[Unreleased]` section exists for exactly this**: at write time you do not know the version, but you know what changed.

What to write and what to skip:

| Change | Write it? |
|---|---|
| User-visible (new capability, behavior change, config field) | Yes |
| A place that gave the wrong result now gives the right one | Yes |
| Docs only, CI, test infrastructure, dependency bumps | No (carry the `skip-changelog` label) |

The `skip-changelog` label governs the Release Notes that GitHub generates from `.github/release.yml`,
which is a separate path from the hand-written `CHANGELOG.md` — a docs-only PR carries the label and skips both.

### Self-review checklist

Before opening a PR I read through my own work:

- [ ] `make check` passes (or the PR body says what was not run and why)
- [ ] `git diff` read top to bottom; no debug leftovers (`fmt.Println`, commented-out blocks, temporary paths)
- [ ] No `config.json`, no vendor key in the staging area
- [ ] `app/routes_gen.go` matches `routes/routes.json` (run `make gen` after changing routing)
- [ ] Commit messages follow AGENTS.md (`type(scope): short Chinese sentence`, one reason per commit)
- [ ] Every number in the PR description is reproducible
- [ ] New features ran `E2E_AGENT=claude make e2e` (when gateway behavior is involved)
- [ ] User-visible changes are in the `[Unreleased]` section of both `CHANGELOG.md` and `docs/en/CHANGELOG.md`

### What CI is for

CI runs **only the deterministic layer**: `make check` (routes --check / build / vet / test / gofmt).
Containerized e2e and `make vuln` are not in CI — see "CI runs only the
deterministic layer" in `AGENTS.md`.

So **green CI does not mean verified**. For anything touching gateway behavior, "verified" means e2e ran locally,
and the PR description has to say so.

### Merging

- Default to **squash merge**: one issue, one commit on `main`, clean history
- Unless a commit deserves to stay in history on its own (a version bump, for example)
- Before merging, confirm the PR is green and that "how it was verified" is real

After merging:

```bash
git checkout main && git pull
git branch -d <branch>
```

## Release

Release is a **separate step**, never mixed into feature PRs:

1. All feature PRs merged
2. The rules in `docs/dev/release.md` decide the version (three parts, top-down, one part per release)
3. A standalone `chore(release): vX.Y.Z` commit
4. Tag it, push the tag, publish the GitHub Release
5. The release body uses `.github/RELEASE_NOTES_TEMPLATE.md`

**Never do any of this in a feature PR**: no tagging, no version bumps, no tag pushes.
CHANGELOG entries are written in the feature PR (into `[Unreleased]`, see "CHANGELOG entries travel with the feature PR" above);
at release time all you do is rename `[Unreleased]` to the version section.

### The three version parts

| Part | When it moves |
|---|---|
| MAJOR | Incompatible changes (never during 2.x; strict SemVer starts at 3.0) |
| MINOR | A new user-visible capability; during 2.x it also carries breaking changes |
| PATCH | A fix that changes a result |

Dependency bumps, CI, docs and code cleanup never get a release of their own — they wait for the next
version that carries a feature or a fix. The current version is the latest tag
(`git tag --sort=-v:refname | head -1`); the full rule is in `release.md`.

## Execution conventions for the agent

What I (the agent) do at each point:

| Situation | Action |
|---|---|
| You describe a piece of work with clear scope | Open an issue (symptom/expectation/scope/acceptance), comment to claim it, cut a branch |
| The scope is not clear | Open the issue with `needs-design`, list the open questions, and ask you |
| The change is ready to look at as a whole | Open the PR (description per the template above) with "how it was verified" actually run and filled in |
| A small change (typo, obvious doc polish) | No issue; branch + PR, with "no linked issue" in the description |
| The PR needs your decision | Stop and wait: merging, releasing, and any change to issue scope |
| You said "commit" explicitly | Commit; if you did not, leave the working tree changes uncommitted |

**What I never do on my own**: merge, release, open an issue without telling you, or change an issue's
scope. Pushing needs your word — or, with the PR already open and CI green, if you said
"commit and push", then I push.

## Common commands

```bash
# Issue
gh issue create --title "…" --body-file issue.md --label bug
gh issue list --label needs-design

# Branch
git switch -c fix/short-description

# PR
gh pr create --title "…" --body-file pr.md
gh pr view --web

# After merging
git checkout main && git pull && git branch -d <branch>
```

**Always send the body through a file** (`--body-file`), never inline `-b "…"`: descriptions carry code blocks and indentation,
and inline quoting trips over them. Same reason commit messages go through `git commit -F`.

## Pushing

This machine resolves GitHub URLs to SSH globally:

```text
url.git@github.com:.insteadOf https://github.com/
```

So `git push`, `git pull` and `gh repo clone` all go over SSH — **the ordinary commands work**, no special
URLs to remember. Editing `.github/workflows/` pushes fine too: an HTTPS OAuth token is rejected (no
`workflow` scope), an SSH key has no such limit, and it can only run git operations, which is less privilege
than a token with `repo` scope.

If the rule ever disappears (new machine, reinstall), restore it:

```bash
git config --global url.git@github.com:.insteadOf https://github.com/
```
