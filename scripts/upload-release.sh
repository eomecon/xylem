#!/bin/bash
# Mirror a release to every host we publish on: Gitee, GitCode, and the install scripts that
# live in the website repo's public/xylem/.
#
#   ./scripts/upload-release.sh 2.10.0            publish / repair
#   ./scripts/upload-release.sh 2.10.0 --check    reconcile only, exit 1 on any mismatch
#
# GitHub is the source of truth and is never written here: its artifacts come from the release
# workflow on the tag. This script only reads them.
#
# Gitee and GitCode are driven through their REST v5 API with plain curl — no CLI has to be
# installed, which is what lets the same script run locally and inside GitHub Actions.
#
# Credentials come from GITEE_TOKEN / GITCODE_TOKEN / WEBSITE_PAT when set (CI), otherwise from
# the local CLI credential files (local runs need no exports).

set -euo pipefail

if [ $# -lt 1 ]; then
    echo "Usage: $0 <version> [--check]" >&2
    echo "Example: $0 2.10.0" >&2
    exit 1
fi

VERSION="${1#v}"
TAG="v$VERSION"
CHECK=0
[ "${2:-}" = "--check" ] && CHECK=1

# Headings are "## [2.10.2] - date", not "## 2.10.2".
changelog_notes() {
    awk -v ver="$VERSION" '
        $0 ~ "^## \\[" ver "\\]" {flag=1; next}
        /^## / {flag=0}
        flag
    ' CHANGELOG.md | sed '/^$/d'
}

DIST_DIR="dist"
GITHUB_REPO="eomecon/xylem"
GITEE_REPO="eomecon/xylem"
GITCODE_REPO="eomecon/xylem"
WEBSITE_REPO="eomecon/website"

die() { echo "Error: $*" >&2; exit 1; }

# --- credentials -------------------------------------------------------------
GITEE_TOKEN="${GITEE_TOKEN:-$(grep -h 'token:' "$HOME/.config/gitee/credentials.yml" 2>/dev/null | sed 's/.*token: *//' | tr -d '"'"'"'' | head -1)}"
GITCODE_TOKEN="${GITCODE_TOKEN:-$(python3 - <<'PY' 2>/dev/null || true
import json, pathlib
try:
    data = json.loads((pathlib.Path.home() / ".config/gc/auth.json").read_text())
    for host in data.get("hosts", {}).values():
        for user in host.get("users", {}).values():
            if user.get("token"):
                print(user["token"])
                raise SystemExit
except Exception:
    pass
PY
)}"
WEBSITE_PAT="${WEBSITE_PAT:-$(gh auth token 2>/dev/null || true)}"
# The GitCode CLI reads GC_TOKEN from the environment and needs no login file with it, which is
# how it runs in CI (a stored ~/.config/gc/auth.json only exists on the maintainer's machine).
GITCODE_TOKEN="${GITCODE_TOKEN:-${GC_TOKEN:-}}"
export GC_TOKEN="${GC_TOKEN:-$GITCODE_TOKEN}"

# --- artifacts ---------------------------------------------------------------
# dist/ may be left over from another version. Compare it with this tag's checksums.txt on
# GitHub and re-download when it differs: publishing a stale dist is how v2.10.0 ended up
# serving v0.5.0 binaries from every host.
mkdir -p "$DIST_DIR"
REMOTE_CK=$(gh release download "$TAG" --repo "$GITHUB_REPO" --pattern "checksums.txt" --output - 2>/dev/null || true)
LOCAL_CK=$(cat "$DIST_DIR/checksums.txt" 2>/dev/null || true)
if [ -z "$REMOTE_CK" ] || [ "$REMOTE_CK" != "$LOCAL_CK" ] || ! ls "$DIST_DIR"/*.tar.gz >/dev/null 2>&1; then
    echo "dist/ does not match $TAG on GitHub, downloading..."
    rm -f "$DIST_DIR"/*.tar.gz "$DIST_DIR/checksums.txt"
    gh release download "$TAG" --repo "$GITHUB_REPO" --dir "$DIST_DIR" \
        --pattern "*.tar.gz" --pattern "checksums.txt" --clobber
fi
[ -f "$DIST_DIR/checksums.txt" ] || die "checksums.txt missing in $DIST_DIR"
(cd "$DIST_DIR" && sha256sum -c checksums.txt >/dev/null) || die "$DIST_DIR does not match its checksums.txt"

ARTIFACTS=()
while IFS= read -r f; do ARTIFACTS+=("$DIST_DIR/$f"); done < <(awk '{print $2}' "$DIST_DIR/checksums.txt")
ARTIFACTS+=("$DIST_DIR/checksums.txt")

size_of() { stat -c %s "$1" 2>/dev/null || stat -f %z "$1"; }

api() { # api <base> <token> <method> <path> [curl args...]
    local base="$1" token="$2" method="$3" path="$4"; shift 4
    curl -sS -X "$method" "$base$path?access_token=$token" -H "Authorization: Bearer $token" "$@"
}

mirror_host() { # mirror_host <label> <api-base> <repo> <token>
    local label="$1" base="$2" repo="$3" token="$4"
    [ -n "$token" ] || die "$label: token missing (set GITEE_TOKEN/GITCODE_TOKEN or log in locally)"
    echo "=== $label ==="
    local release_id
    release_id=$(api "$base" "$token" GET "/repos/$repo/releases/tags/$TAG" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("id") or "")' 2>/dev/null || true)
    if [ -z "$release_id" ]; then
        if [ "$CHECK" = 1 ]; then echo "  release $TAG missing"; return 1; fi
        echo "  release $TAG missing, creating..."
        local notes target_commitish resp
        notes=$(changelog_notes)
        [ -n "$notes" ] || notes="Release $VERSION"
        target_commitish=$(git rev-parse -q --verify "$TAG^{commit}" 2>/dev/null || true)
        [ -n "$target_commitish" ] || target_commitish=main
        resp=$(VERSION="$VERSION" TAG="$TAG" NOTES="$notes" TARGET_COMMITISH="$target_commitish" python3 -c '
import json, os
print(json.dumps({
    "tag_name": os.environ["TAG"],
    "name": "xylem " + os.environ["VERSION"],
    "body": os.environ["NOTES"],
    "target_commitish": os.environ["TARGET_COMMITISH"],
}))
' | api "$base" "$token" POST "/repos/$repo/releases" -H 'Content-Type: application/json' --data-binary @-)
        release_id=$(printf '%s' "$resp" | python3 -c 'import sys,json;print(json.load(sys.stdin).get("id") or "")' 2>/dev/null || true)
        [ -n "$release_id" ] || die "$label: could not create release $TAG: $(printf '%s' "$resp" | head -c 300)"
        echo "  created release id=$release_id"
    fi

    local existing rc=0 row want_id have_size name local_size resp
    existing=$(api "$base" "$token" GET "/repos/$repo/releases/$release_id/attach_files" | python3 -c '
import sys, json
for a in json.load(sys.stdin) or []:
    print("%s\t%s\t%s" % (a.get("name"), a.get("id"), a.get("size")))
' 2>/dev/null || true)

    for f in "${ARTIFACTS[@]}"; do
        name=$(basename "$f"); local_size=$(size_of "$f")
        row=$(printf '%s\n' "$existing" | awk -F'\t' -v n="$name" '$1==n {print; exit}')
        if [ -n "$row" ]; then
            want_id=$(printf '%s' "$row" | cut -f2)
            have_size=$(printf '%s' "$row" | cut -f3)
            if [ "$have_size" = "$local_size" ]; then echo "  $name (ok)"; continue; fi
            rc=1
            if [ "$CHECK" = 1 ]; then
                echo "  $name (MISMATCH: remote $have_size vs local $local_size)"
                continue
            fi
            echo "  $name (replacing: remote $have_size vs local $local_size)"
            api "$base" "$token" DELETE "/repos/$repo/releases/$release_id/attach_files/$want_id" >/dev/null
        fi
        if [ "$CHECK" = 1 ]; then echo "  $name (MISSING)"; rc=1; continue; fi
        printf '  %s... ' "$name"
        resp=$(api "$base" "$token" POST "/repos/$repo/releases/$release_id/attach_files" -F "file=@$f")
        if printf '%s' "$resp" | grep -q '"size"'; then
            echo "uploaded"
        else
            echo "FAILED: $(printf '%s' "$resp" | head -c 140)"
            rc=1
        fi
    done
    return $rc
}

mirror_gitcode() { # GitCode's public v5 API exposes no release/asset ids, so its official CLI does the work
    local repo="$1"
    echo "=== GitCode ==="
    if ! command -v gitcode >/dev/null 2>&1; then
        die "gitcode CLI not found: the GitCode release API needs it (see docs/dev/release.md)"
    fi
    gitcode auth status 2>&1 | grep -q 'Logged in' || die "gitcode is not logged in (GC_CONFIG_DIR / gitcode auth login)"

    local rc=0 existing
    if ! gitcode release view "$TAG" -R "$repo" >/dev/null 2>&1; then
        if [ "$CHECK" = 1 ]; then echo "  release $TAG missing"; return 1; fi
        echo "  release $TAG missing, creating..."
        local notes
        notes=$(changelog_notes)
        gitcode release create "$TAG" -R "$repo" --title "xylem $VERSION" --notes "${notes:-Release $VERSION}" >/dev/null
    fi
    existing=$(gitcode release view "$TAG" -R "$repo" --json 2>/dev/null | python3 -c '
import sys, json
for a in json.load(sys.stdin).get("assets", []) or []:
    print("%s\t%s\t%s" % (a.get("name"), a.get("id"), a.get("size")))
' 2>/dev/null || true)

    local f name local_size row want_id have_size
    for f in "${ARTIFACTS[@]}"; do
        name=$(basename "$f"); local_size=$(size_of "$f")
        row=$(printf '%s\n' "$existing" | awk -F'\t' -v n="$name" '$1==n {print; exit}')
        if [ -n "$row" ]; then
            want_id=$(printf '%s' "$row" | cut -f2)
            have_size=$(printf '%s' "$row" | cut -f3)
            if [ "$have_size" = "$local_size" ]; then echo "  $name (ok)"; continue; fi
            rc=1
            if [ "$CHECK" = 1 ]; then
                echo "  $name (MISMATCH: remote $have_size vs local $local_size)"; continue
            fi
            echo "  $name (replacing: remote $have_size vs local $local_size)"
            gitcode release delete-asset "$TAG" "$want_id" -R "$repo" --yes >/dev/null 2>&1 || true
        fi
        if [ "$CHECK" = 1 ]; then echo "  $name (MISSING)"; rc=1; continue; fi
        printf '  %s... ' "$name"
        if gitcode release upload "$TAG" "$f" -R "$repo" >/dev/null 2>&1; then
            echo "uploaded"
        else
            echo "FAILED"
            rc=1
        fi
    done
    return $rc
}

echo "Release $TAG (check mode: $CHECK)"
echo ""

RC=0
mirror_host "Gitee" "https://gitee.com/api/v5" "$GITEE_REPO" "$GITEE_TOKEN" || RC=1
echo ""
mirror_gitcode "$GITCODE_REPO" || RC=1

if [ "$CHECK" = 0 ]; then
    echo ""
    echo "=== website $WEBSITE_REPO ==="
    [ -n "$WEBSITE_PAT" ] || die "WEBSITE_PAT missing (needed to push $WEBSITE_REPO)"
    TMP_WEBSITE=$(mktemp -d "${TMPDIR:-/tmp}/xylem-website.XXXXXX")
    if git clone -q "https://x-access-token:$WEBSITE_PAT@github.com/$WEBSITE_REPO.git" "$TMP_WEBSITE/website" 2>/dev/null; then
        mkdir -p "$TMP_WEBSITE/website/public/xylem"
        cp scripts/install.sh scripts/install.ps1 "$TMP_WEBSITE/website/public/xylem/"
        chmod +x "$TMP_WEBSITE/website/public/xylem/install.sh"
        git -C "$TMP_WEBSITE/website" add public/xylem
        if git -C "$TMP_WEBSITE/website" status --porcelain -- public/xylem | grep -q .; then
            git -C "$TMP_WEBSITE/website" -c user.name="eomecon" -c user.email="eomecon@users.noreply.github.com" \
                commit -q -m "chore(xylem): sync install scripts $TAG"
            git -C "$TMP_WEBSITE/website" push -q origin HEAD && echo "  synced" || echo "  push FAILED"
        else
            echo "  already current, skipped"
        fi
    else
        echo "  clone failed, skipped"
    fi
    rm -rf "$TMP_WEBSITE"
fi

echo ""
if [ "$CHECK" = 1 ]; then
    if [ "$RC" = 0 ]; then echo "all hosts match GitHub for $TAG"; else echo "mismatches found for $TAG" >&2; fi
fi
exit $RC
