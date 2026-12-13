#!/bin/bash
# Copy the release credentials we keep locally into GitHub Actions secrets of every repo
# that publishes, so each one can run the same mirror script.
#
#   ./scripts/sync-repo-secrets.sh --all            every repo of the account
#   ./scripts/sync-repo-secrets.sh --repos xylem,website
#   ./scripts/sync-repo-secrets.sh --all --dry-run   only list what would change
#
# Why a script and not organisation secrets: on GitHub, org-level secrets only exist for an
# organisation. The account here is a user account, so "global" can only mean replicating the
# same names into each repo (or converting the account into an organisation, which is a
# one-way change the owner has to make).
#
# Values are read from the local CLI credential files or the environment and are never echoed;
# gh reads them from stdin. `--dry-run` prints repo names only.

set -euo pipefail

OWNER="eomecon"
SECRETS=(GITEE_TOKEN GITCODE_TOKEN WEBSITE_PAT)

MODE=""
REPOS=()
DRY_RUN=0
while [ $# -gt 0 ]; do
    case "$1" in
    --all) MODE=all ;;
    --repos) MODE=repos; IFS=',' read -r -a REPOS <<<"$2"; shift ;;
    --secrets) IFS=',' read -r -a SECRETS <<<"$2"; shift ;;
    --dry-run) DRY_RUN=1 ;;
    *) echo "Usage: $0 --all|--repos a,b,c [--secrets A,B] [--dry-run]" >&2; exit 1 ;;
    esac
    shift
done
[ -n "$MODE" ] || { echo "Usage: $0 --all|--repos a,b,c [--secrets A,B] [--dry-run]" >&2; exit 1; }

value_of() {
    case "$1" in
    GITEE_TOKEN)
        printf '%s' "${GITEE_TOKEN:-$(grep -h 'token:' "$HOME/.config/gitee/credentials.yml" 2>/dev/null | sed 's/.*token: *//' | tr -d '"'"'"'' | head -1)}"
        ;;
    GITCODE_TOKEN)
        printf '%s' "${GITCODE_TOKEN:-$(python3 - <<'PY' 2>/dev/null || true
import json, pathlib
try:
    data = json.loads((pathlib.Path.home() / ".config/gc/auth.json").read_text())
    for host in data.get("hosts", {}).values():
        for user in host.get("users", {}).values():
            if user.get("token"):
                print(user["token"]); raise SystemExit
except Exception:
    pass
PY
)}"
        ;;
    WEBSITE_PAT)
        printf '%s' "${WEBSITE_PAT:-$(gh auth token 2>/dev/null || true)}"
        ;;
    esac
}

for name in "${SECRETS[@]}"; do
    [ -n "$(value_of "$name")" ] || { echo "Error: no local value for $name" >&2; exit 1; }
done

if [ "$MODE" = all ]; then
    mapfile -t REPOS < <(gh repo list "$OWNER" --limit 200 --json name --jq '.[].name')
fi

echo "Repos: ${#REPOS[@]}${DRY_RUN:+ (dry run: $DRY_RUN)}"
for repo in "${REPOS[@]}"; do
    if [ "$DRY_RUN" = 1 ]; then
        echo "  $OWNER/$repo: would set ${SECRETS[*]}"
        continue
    fi
    for name in "${SECRETS[@]}"; do
        value_of "$name" | gh secret set "$name" --repo "$OWNER/$repo" >/dev/null
    done
    echo "  $OWNER/$repo: ${SECRETS[*]} set"
done
