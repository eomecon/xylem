#!/bin/bash
# Fill the website's docs collection from the docs in this repo.
#
# The docs are written and reviewed here; the site only renders them, so the site's content
# directory is generated, never hand-edited:
#
#   ./scripts/sync-docs-to-website.sh ../website      # writes src/content/docs/xylem/*.md
#
# Title comes from the first H1, description from the first paragraph, order from the table
# below — that keeps the markdown free of frontmatter we would have to maintain twice.

set -euo pipefail

DEST_ROOT="${1:?usage: $0 <path-to-website-repo>}"
SRC_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$DEST_ROOT/src/content/docs/xylem"
[ -d "$DEST_ROOT/src" ] || { echo "Error: $DEST_ROOT does not look like the website repo" >&2; exit 1; }

mkdir -p "$OUT"
python3 - "$OUT" "$SRC_ROOT/docs" <<'PY'
import json, pathlib, re, sys

out = pathlib.Path(sys.argv[1])
src = pathlib.Path(sys.argv[2])

# 站点发布哪几篇：源文件 → 栏目与排序（顺序也是侧栏顺序）
PLAN = [
    ("guide", "configuration", "guide-configuration", 1),
    ("guide", "cli", "guide-cli", 2),
    ("guide", "surrealdb", "guide-surrealdb", 3),
    ("guide", "troubleshooting", "guide-troubleshooting", 4),
    ("design", "architecture", "design-architecture", 5),
    ("design", "protocols", "design-protocols", 6),
    ("design", "routing", "design-routing", 7),
    ("dev", "development", "dev-development", 8),
    ("dev", "release", "dev-release", 9),
]

def first_heading(text):
    for line in text.split("\n"):
        if line.startswith("# "):
            return line[2:].strip()
    return ""

def first_paragraph(text):
    body = re.sub(r"^# .*\n", "", text, count=1)
    for block in body.split("\n\n"):
        b = block.strip()
        if not b or b.startswith(("#", "|", "```", ">", "-", "*")) or re.match(r"^\d+\.", b):
            continue
        b = re.sub(r"\[([^\]]+)\]\([^)]+\)", r"\1", b)
        b = re.sub(r"[`*_]", "", b).replace("\n", " ")
        return b[:160]
    return ""

count = 0
for section, name, slug, order in PLAN:
    path = src / section / f"{name}.md"
    if not path.exists():
        print(f"skip {path} (missing)")
        continue
    text = path.read_text()
    desc = first_paragraph(text) or first_heading(text)
    front = "\n".join([
        "---",
        f"title: {json.dumps(first_heading(text) or name, ensure_ascii=False)}",
        f"description: {json.dumps(desc, ensure_ascii=False)}",
        f"section: {section}",
        f"order: {order}",
        "lang: zh",
        "---",
        "",
    ])
    (out / f"{slug}.md").write_text(front + text)
    count += 1
print(f"wrote {count} doc(s) to {out}")
PY
