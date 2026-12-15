#!/bin/bash
# Copy the install scripts into the website repository, which serves the official
# https://eomecon.com/xylem/install.sh (and install.ps1).
#
#   ./scripts/sync-install-to-website.sh              push to eomecon/website
#   ./scripts/sync-install-to-website.sh --dry-run    show the diff, write nothing
#
# The files in `public/xylem/` are copies, not symlinks, so this has to run after
# `scripts/install.sh` or `scripts/install.ps1` changes — otherwise the site keeps
# serving the previous script.
#
# Credentials: WEBSITE_PAT when set, otherwise `gh auth token`. Only the website
# repository is written; GitHub Releases remain the only distribution channel.

set -euo pipefail

DRY_RUN=0
[ "${1:-}" = "--dry-run" ] && DRY_RUN=1

WEBSITE_REPO="eomecon/website"
SRC_ROOT="$(cd "$(dirname "$0")/.." && pwd)"

die() { echo "Error: $*" >&2; exit 1; }

PAT="${WEBSITE_PAT:-$(gh auth token 2>/dev/null || true)}"
[ -n "$PAT" ] || die "WEBSITE_PAT is not set and gh is not logged in"

TMP=$(mktemp -d "${TMPDIR:-/tmp}/xylem-website.XXXXXX")
trap 'rm -rf "$TMP"' EXIT

git clone -q "https://x-access-token:$PAT@github.com/$WEBSITE_REPO.git" "$TMP/website" \
    || die "could not clone $WEBSITE_REPO"

mkdir -p "$TMP/website/public/xylem"
cp "$SRC_ROOT/scripts/install.sh" "$SRC_ROOT/scripts/install.ps1" "$TMP/website/public/xylem/"
chmod +x "$TMP/website/public/xylem/install.sh"
git -C "$TMP/website" add public/xylem

if ! git -C "$TMP/website" status --porcelain -- public/xylem | grep -q .; then
    echo "public/xylem is already current, nothing to do"
    exit 0
fi

git -C "$TMP/website" --no-pager diff --cached --stat -- public/xylem
if [ "$DRY_RUN" = 1 ]; then
    echo "dry run: not committing"
    exit 0
fi

git -C "$TMP/website" -c user.name="eomecon" -c user.email="eomecon@users.noreply.github.com" \
    commit -q -m "chore(xylem): sync install scripts"
git -C "$TMP/website" push -q origin HEAD && echo "synced to $WEBSITE_REPO"
