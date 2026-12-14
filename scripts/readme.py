#!/usr/bin/env python3
"""Generate the per-host READMEs from one set of source bodies.

Truth lives in docs/readme/src/{zh,en}.md (with {{placeholders}}); each host has a
manifest in docs/readme/platforms/*.json saying which body it uses, where the result
goes, and what the placeholders expand to.

  scripts/readme.py            write every output
  scripts/readme.py --check    verify outputs on disk match, and that no host edition
                               names a competing host (Gitee/GitCode editions must not
                               mention GitHub, and vice versa)

The CI runs --check, so a hand-edited generated file or a stray "github.com" in the
Gitee edition fails the build instead of shipping.
"""

import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
SRC = ROOT / "docs" / "readme" / "src"
PLATFORMS = ROOT / "docs" / "readme" / "platforms"

# A host edition may not advertise a competing host: Gitee and GitCode sit in a market
# where naming each other (or GitHub) in the project page is a liability, so the cn
# editions are linted for it.
FORBIDDEN = {
    "gitee": [r"github", r"gitcode", r"gitlab", r"bitbucket"],
    "gitcode": [r"github", r"gitee", r"gitlab", r"bitbucket"],
    "github": [],
}

PLACEHOLDER = re.compile(r"\{\{(\w+)\}\}")


def render(platform: dict, output: dict) -> str:
    body = (SRC / f"{output['src']}.md").read_text()
    values = dict(platform.get("vars", {}))
    for key, value in output.items():
        if key in ("src", "file"):
            continue
        values[key] = value
    # Missing placeholders are an error, not an empty string: a silently blank badge
    # block is how a README ends up looking broken on one host only.
    def sub(match):
        key = match.group(1)
        if key not in values:
            raise SystemExit(f"{platform['label']}/{output['file']}: no value for {{{{{key}}}}}")
        return values[key]

    text = PLACEHOLDER.sub(sub, body)
    text = re.sub(r"\n{3,}", "\n\n", text).lstrip("\n")
    return text if text.endswith("\n") else text + "\n"


def docs_gap(text: str) -> list[str]:
    """Docs linked from an English page that have no docs/en/ counterpart."""
    missing = []
    for match in re.finditer(r"\]\((docs/[^)#]+)", text):
        path = ROOT / match.group(1)
        if not path.exists() or match.group(1).startswith("docs/en/"):
            continue
        if not (ROOT / "docs" / "en" / match.group(1)[len("docs/"):]).exists():
            missing.append(match.group(1))
    return sorted(set(missing))


def lint(platform: dict, text: str, file: str) -> list[str]:
    problems = []
    for pattern in FORBIDDEN.get(platform["label"], []):
        for match in re.finditer(pattern, text, re.I):
            line = text[: match.start()].count("\n") + 1
            snippet = text.split("\n")[line - 1].strip()[:100]
            problems.append(f"{file}:{line}: mentions {match.group(0)!r} → {snippet}")
    return problems


def main() -> int:
    check = "--check" in sys.argv
    problems, stale = [], []
    for manifest in sorted(PLATFORMS.glob("*.json")):
        platform = json.loads(manifest.read_text())
        for output in platform["outputs"]:
            text = render(platform, output)
            problems += lint(platform, text, output["file"])
            if output["src"] == "en":
                gap = docs_gap(text)
                if gap:
                    print(f"{output['file']}: {len(gap)} linked doc(s) have no English version yet: "
                          + ", ".join(gap))
            target = ROOT / output["file"]
            if check:
                current = target.read_text() if target.exists() else ""
                if current != text:
                    stale.append(output["file"])
            else:
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(text)
                print(f"wrote {output['file']} ({platform['label']}, {output['src']})")

    if problems:
        print("\n".join(problems), file=sys.stderr)
        print(f"\n{len(problems)} cross-host mention(s): fix the source body or the manifest.", file=sys.stderr)
        return 1
    if stale:
        for name in stale:
            print(f"out of date: {name} (run make readme)", file=sys.stderr)
        return 1
    if check:
        print("readme outputs are up to date")
    return 0


if __name__ == "__main__":
    sys.exit(main())
