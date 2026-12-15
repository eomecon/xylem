#!/usr/bin/env python3
"""Generate the READMEs from one set of source bodies.

Truth lives in docs/readme/src/{zh,en}.md (with {{placeholders}}); GitHub has a
manifest in docs/readme/platforms/*.json saying which body it uses, where the
result goes, and what the placeholders expand to.

  scripts/readme.py            write every output
  scripts/readme.py --check    verify outputs on disk match

The CI runs --check, so a hand-edited generated file fails the build instead of
shipping.
"""

import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
SRC = ROOT / "docs" / "readme" / "src"
PLATFORMS = ROOT / "docs" / "readme" / "platforms"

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


def main() -> int:
    check = "--check" in sys.argv
    stale = []
    for manifest in sorted(PLATFORMS.glob("*.json")):
        platform = json.loads(manifest.read_text())
        for output in platform["outputs"]:
            text = render(platform, output)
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

    if stale:
        for name in stale:
            print(f"out of date: {name} (run make readme)", file=sys.stderr)
        return 1
    if check:
        print("readme outputs are up to date")
    return 0


if __name__ == "__main__":
    sys.exit(main())
