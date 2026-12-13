# One page for the owner

The process lives in [`workflow.md`](./workflow.md). This page covers only **what you do** — the rest is the agent's job.

## You only show up three times

| Where you show up | What you actually do | Time |
|---|---|---|
| Scoping an issue | Read it once, say only "too much / too little / wrong direction" | 30 seconds |
| Merging a PR | Look at four things: what changed / why / how it was verified / blast radius | 2 minutes |
| Release | Say "ship it" | 10 seconds |

Writing code, opening branches, writing PR descriptions, running verification and writing the CHANGELOG all happen without you.

## What one change looks like

1. You state the intent ("we're on tag 2.5, can we reset?")
2. The agent opens an issue: symptom / expectation / scope (including **what is explicitly out**) / acceptance
3. **You correct the scope once** — the cheapest correction in the whole flow; changing one sentence costs a hundredth of changing code
4. The agent cuts a branch, makes the change and opens a PR: diff summary + how it was verified (real numbers required) + blast radius
5. You nod, merge, and `Closes #N` closes the issue automatically
6. The CHANGELOG entry is already written into `[Unreleased]` by the feature PR, so releasing only renames it and tags

## Decision table: you want to change X, which path

| What you want to do | How it goes |
|---|---|
| A typo, a comment, pure doc polish | One commit + PR, description says "no linked issue" |
| Fix one clear bug | Issue (`bug`) → branch → PR |
| Add a capability / refactor / unsure of the approach | Issue + `needs-design`, **discuss before writing** |
| Production broke | Merge a hotfix branch first, backfill an issue + CHANGELOG afterwards (`bug`) |
| Just your taste / preference | It does not go into the repository, tell the agent directly |

## Six traps (you will hit these coming from "think it, push it")

1. **Stuffing several things into one PR** — if one has to roll back, the other two roll back with it. Standard: one commit, one reason to roll back.
2. **Writing "optimize X" in an issue** — that cannot be accepted. "More robust" is not an expectation; "returns 502 instead of 500 after three retries still fail" is.
3. **Forgetting "what is explicitly out"** — that paragraph blocks scope creep, and it tells later readers that something was left out on purpose, not by accident.
4. **Writing "tested" in a PR** — write numbers: `first frame 2006ms, whole answer 2609ms`.
5. **Quietly widening the change when the direction turns wrong halfway** — change the scope on the issue first, then decide whether to cut a new branch.
6. **Wanting to skip the process in an emergency** — you can merge fast, but you cannot leave no trace: hotfix branch + backfill the issue and CHANGELOG.

## Remember in one sentence

The value of this process is not today, it is **you three months from now**. A one-person project needs it more than a team does, because nobody else remembers why you changed it that way.
