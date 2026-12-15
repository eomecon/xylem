# Release

## Version numbers

Three-part `MAJOR.MINOR.PATCH` (such as `v2.6.0`), following SemVer.

| Part | When it moves | Example |
|---|---|---|
| MAJOR | From 3.0 on: incompatible changes (no MAJOR bump during 2.x; breaking changes go in MINOR) | `2.x.x` → `3.0.0` |
| MINOR | A new user-visible capability (a new protocol entry, a new agent, a new config key); during 2.x it also carries breaking changes | `2.6.0` → `2.7.0` |
| PATCH | Fixes: places that gave the wrong result now give the right one | `2.6.0` → `2.6.1` |

Always decide top-down: first ask whether MAJOR moves, then MINOR, then PATCH. A release whose three parts
match the previous one is pointless — accumulate those changes into the next version instead of releasing them.

**Changes that only touch the build layer get no version by default.** Docs, CI config, test infrastructure
and toolchain changes are not worth a release of their own — accumulate them and ship them with the next
feature or fix. If you really need to mark a build count, use semver build metadata (such as
`v2.6.0+build.3`), which takes no part in ordering.

**Version numbers don't skip ahead**: one release moves one part. If you are releasing `2.7.0`, don't release
`2.7.1` in the same batch — accumulate the changes.

**The comparison logic is already generic**: `versionParts` in `internal/cli/update.go` splits on `.` into any
number of numeric parts, so three-part versions compare correctly with no code change.

> **History**: this repository once used four-part versions `MAJOR.MINOR.PATCH.BUILD` (such as `v2.5.1.0`).
> That stopped at 2.6.0; four-part versions are not valid semver, and with no `/v2` in the module path, `go get` cannot resolve them correctly.

## Version lines (revised 2026-12-09)

- **2.x = the pre-stable development line.** No backward-compatibility promise; breaking changes show up as MINOR (for example, 2.5 → 2.6 may change the HTTP interface, config fields or CLI flags outright).
- **3.0.0 = the first stable release.** From 3.0.0 on, SemVer holds: only breaking changes bump MAJOR.
- Four-part versions `MAJOR.MINOR.PATCH.BUILD` stopped at 2.6.0; use three parts, `MAJOR.MINOR.PATCH`.
- The decision order is unchanged: top-down, one part per release.

## Version lines (revised 2026-12-15)

From `2.10.0` until `3.0.0`, the middle part stays at `10`. Each release that actually ships increments only the last part: `2.10.1`, `2.10.2`, then `2.10.10`, `2.10.100`. No zero-padding, so never `2.10.01`. `2.x` still promises no compatibility, so removals go in the last part too, and do not bump the middle part. The middle part moves when this generation ends; the stable line is `3.0.0`. One release moves one part. From this release on, this section replaces the table row that sent 2.x breaking changes through MINOR.

## Open question: Go module shape (deferred to 3.0 planning)

Current state, recorded for that decision:

- The module path in `go.mod` is `github.com/eomecon/xylem`, **with no `/v2` suffix**
- Four-part tags (such as `v2.5.1.0`) are not valid semver
- Measured: `go list -m github.com/eomecon/xylem@v2.5.1.0` resolves to a pseudo-version `v1.0.1-0.2026…`, not to that tag
- After switching to three-part versions, `go get` fails outright with "module path must match major version" because the module path has no `/v2`

So during 2.x this repository is **explicitly not distributed as a Go module**; it ships binaries, container images and an install script only. If 3.0 needs to be distributed as a library, the module path must become `github.com/eomecon/xylem/v3` and tags use three parts, `v3.0.0`.

## Flow

CHANGELOG entries are written **in the feature PR** (into the `[Unreleased]` section; see "CHANGELOG entries
travel with the feature PR" in `docs/dev/workflow.md`). The release step **only renames**, it writes nothing:

```bash
# 1) Rename the [Unreleased] section of CHANGELOG.md to the new version section (add the date), in both the Chinese and English copies
git add CHANGELOG.md docs/en/CHANGELOG.md
git commit -m "chore(release): vX.Y.Z"

# 2) Tag and push (the tag triggers the release workflow)
git tag -a vX.Y.Z -m "vX.Y.Z: <one-line topic>"
git push origin main && git push origin vX.Y.Z

# 3) Wait for Actions to finish, then fill in the release body
gh release edit vX.Y.Z --notes-file notes.md
```

Before releasing, confirm that the entries in the `[Unreleased]` section really all belong in this version.
Changes that do not deserve a release of their own (docs-only, CI, test infrastructure) never go into
`[Unreleased]` in the first place — they accumulate until a version with a feature or fix ships.

## Artifacts

`.github/workflows/release.yml` cross-compiles darwin/linux/windows × amd64/arm64 and produces:

```text
xylem_darwin_arm64.tar.gz
xylem_darwin_amd64.tar.gz
xylem_linux_arm64.tar.gz
xylem_linux_amd64.tar.gz
xylem_windows_amd64.tar.gz
xylem_windows_arm64.tar.gz
checksums.txt
```

The version is injected with `-ldflags "-X github.com/eomecon/xylem/internal/version.Version=${tag}"`
(`internal/cli.Version()` forwards that value), so `xylem version` output should match the tag.

## Mirrors and the website

The release workflow on GitHub produces only the GitHub Release. The Gitee / GitCode mirrors and the website
install scripts are filled in with one command (idempotent, safe to rerun):

```bash
./scripts/upload-release.sh <version>   # e.g. ./scripts/upload-release.sh 2.8.0
```

It does three things:

1. GitHub: upload the artifacts to the existing release, or create the release if there is none;
2. Gitee: upload artifacts through `/attach_files` with `?access_token=` (only the missing ones);
3. Website: sync `scripts/install.sh` and `scripts/install.ps1` into `public/xylem/` in the
   `eomecon/website` repository and push; EdgeOne Pages deploys automatically.

**`dist/` is verified before uploading**: the script compares this version's `checksums.txt` on GitHub with the
local copy, re-downloads the whole directory if they differ, then verifies each file with `sha256sum -c` and
refuses to upload on a mismatch. This exists because when v2.10.0 was released a `dist/` from the v0.5.0 era was
still lying around locally, the script uploaded it as usual, and overwrote the correct artifacts on
GitHub / Gitee / GitCode with old binaries. **Mirrors do not correct themselves**: Gitee and GitCode skip an
attachment whose name already exists, so after a bad upload you must delete the old one and upload again:

```bash
# Gitee: list attachment ids, then delete them one by one
curl -s "https://gitee.com/api/v5/repos/eomecon/xylem/releases/<release-id>/attach_files?access_token=<token>"
curl -s -X DELETE "https://gitee.com/api/v5/repos/eomecon/xylem/releases/<release-id>/attach_files/<file-id>?access_token=<token>"
# GitCode: delete by asset-id (--yes skips the confirmation)
gitcode release view v2.10.0 -R eomecon/xylem --json
gitcode release delete-asset v2.10.0 <asset-id> -R eomecon/xylem --yes
```

The script now does this itself: it compares the remote attachment's **size** with the local file and deletes
and re-uploads on a mismatch; `--check` only reconciles without uploading, exiting 1 on a mismatch.

### Mirror credentials and transports

| Platform | Transport | Credential source |
|---|---|---|
| Gitee | REST v5 (`gitee.com/api/v5`, curl, **no CLI needed**) | `GITEE_TOKEN`; locally reads `~/.config/gitee/credentials.yml` |
| GitCode | the official `gitcode` CLI (the public v5 API returns no release / attachment ids) | the login state under `GC_CONFIG_DIR`, locally `~/.config/gc` by default |
| Website `eomecon/website` | `git clone/push` (`x-access-token`) | `WEBSITE_PAT`; locally falls back to `gh auth token` |

GitHub Actions hosted runners **cannot install `gitcode`**: `gitcode.com/gitcode-cli/cli` returns 403 for
`go install`, `gitcode-cli/cli` has no release artifacts, and the `go.mod` in the GitHub mirror declares a
`gitcode.com/...` path (module path mismatch). But the source can be cloned and built, so
`mirror.yml` compiles a copy on the runner (pinned to commit `3e0d9fb`) and authenticates with the `GC_TOKEN`
environment variable — no self-hosted runner needed.

### How mirror repository code stays in sync

The local repository has **only one remote**: `origin` (GitHub). Code, artifacts and READMEs for Gitee and
GitCode are all pushed by `mirror.yml`; locally you don't need (and no longer have) `gitee` / `gitcode`
remotes, which avoids "now you have to remember to push in two places".

CI runs three steps in order, and the order cannot be reversed:

1. `scripts/upload-release.sh` — artifacts (Gitee REST / GitCode CLI)
2. `scripts/sync-code.sh` — `git push --force` this commit to both mirrors (`--force` because the mirror
   heads carry their own README commit), and push the tag along with it
3. `scripts/publish-readme.sh` — commit that platform's own README back; pushing code directly would
   overwrite it with the English `README.md`

Trigger: automatically when the release completes; to re-run by hand, `make mirror-trigger` (= `gh workflow run mirror.yml`).

Result: **code** in all three repositories sits at the same commit, and the mirror heads are one "README
adapted for this site" commit ahead of GitHub.

### Sharing credentials across repositories

`eomecon` is a **user account**, not an organization — GitHub user accounts have no "account-level secret";
only organizations support `gh secret set NAME --org <org> --visibility all`. So there are two approaches:

1. **Copy into every repository** (the current setup): `scripts/sync-repo-secrets.sh --all` writes
   `GITEE_TOKEN` and `GITCODE_TOKEN` into every repository under the account, and writes `WEBSITE_PAT` only
   to the repositories that push the website. **Rerun it after rotating a token**, and rerun it once for a
   new repository to fill it in.
   ```bash
   ./scripts/sync-repo-secrets.sh --all --dry-run          # first see which repositories would change
   ./scripts/sync-repo-secrets.sh --all                    # write GITEE/GITCODE
   ./scripts/sync-repo-secrets.sh --repos xylem --secrets WEBSITE_PAT
   ```
2. **Convert the account into an organization** (Settings → Account → Convert account to organization):
   repository paths such as `eomecon/x` stay the same, and one org secret is then inherited by every
   repository with no copying. The conversion is irreversible — account type, billing and PAT ownership all
   change — so it is a one-time decision.

Note that a token belongs in **Secrets**, never in **Variables**: Variables are readable as plaintext `vars.*`
inside a workflow, so in a public repository anyone can read them, which makes a key written there public.

`WEBSITE_PAT` is currently a personal token (with very broad permissions), issued to the `xylem` repository
only. The safer route is to create a **fine-grained PAT scoped to `eomecon/website`** (Contents: read/write)
and replace it, so that even if a workflow is poisoned, all it gains is write access to the website repository.
Artifacts on GitHub are produced by the tag's release workflow: after a bad upload, `gh run rerun <run-id>`
re-runs that tag's run to rebuild and overwrite (`workflow_dispatch` does not work — its version number
becomes `0.0.0-dev`).

The website URL is **`https://eomecon.com/xylem/install.sh`** (the script supports `--repo github|gitee|gitcode`
and picks one by region when none is given). The README, release bodies and the install section of
`.github/RELEASE_NOTES_TEMPLATE.md` all use this URL; don't write `raw.githubusercontent.com` again.

> `public/xylem/install.sh` in the website repository is a copy, not a symlink; after changing
> `scripts/install.sh` you must run `upload-release.sh` or sync by hand, or the website version falls behind.

## Release body

The six-section template is in [`.github/RELEASE_NOTES_TEMPLATE.md`](../../../.github/RELEASE_NOTES_TEMPLATE.md):

1. Highlights
2. Added
3. Fixed
4. Breaking changes
5. Upgrading
6. Verification

See [`.github/release.yml`](../../../.github/release.yml) for the automatic labeling rules.

The body supports Markdown. For the last line of the change list, link to the frozen CHANGELOG rather than main:

```markdown
- For details, see [the 2.6.0 section of CHANGELOG.md](https://github.com/eomecon/xylem/blob/v2.6.0/CHANGELOG.md#260---2026-12-07)
```

Anchors are generated from headings: lowercase, punctuation (brackets, dots) removed, spaces turned into
hyphens. For a three-part version the anchor is `260---<date>` (each dot becomes one hyphen). When unsure,
check first:

```bash
curl -sL https://github.com/eomecon/xylem/blob/vX.Y.Z/CHANGELOG.md | grep 'id="user-content-'
```

## Verifying a release

```bash
XYLEM_VERSION=vX.Y.Z XYLEM_INSTALL_DIR=/tmp/verify bash scripts/install.sh
/tmp/verify/xylem version          # should equal X.Y.Z
gh release view vX.Y.Z --json assets --jq '.assets[].name'
```

`releases/latest/download/...` has 1–2 minutes of CDN delay, so installing an older version right after a
release is normal.
