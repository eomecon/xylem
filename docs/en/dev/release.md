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

## Distribution

**GitHub Releases is the only distribution channel.** The tag runs `.github/workflows/release.yml`,
which builds the six archives and publishes them; the install scripts (`scripts/install.sh`,
`scripts/install.ps1`) download from `https://github.com/eomecon/xylem/releases` and nowhere else —
there is no region-based source selection and no mirror repository.

The public URL is **`https://eomecon.com/xylem/install.sh`**: `public/xylem/` in the
`eomecon/website` repository holds a **copy**, not a symlink. After changing `scripts/install.sh` or
`scripts/install.ps1`, push it:

```bash
./scripts/sync-install-to-website.sh            # push to eomecon/website; EdgeOne Pages deploys
./scripts/sync-install-to-website.sh --dry-run  # print the diff, write nothing
```

Credentials come from `WEBSITE_PAT`, falling back to `gh auth token` locally; that PAT only needs
Contents read/write on `eomecon/website`. The README, release bodies and the install section of
`.github/RELEASE_NOTES_TEMPLATE.md` all use this URL; don't write `raw.githubusercontent.com` again.

Artifacts on GitHub are produced by the tag's release workflow: after a bad upload,
`gh run rerun <run-id>` re-runs that tag's run to rebuild and overwrite (`workflow_dispatch` does
not work — its version number becomes `0.0.0-dev`).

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
