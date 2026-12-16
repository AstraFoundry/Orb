"""Find trace wording in runtime source. Matches are leads for manual review."""

import json
import re
from collections import defaultdict
from pathlib import Path

SOURCE = (
    "apps/orbd/internal/runtime/*.go",
    "apps/desktop/infrastructure/computer/*.go",
    "apps/desktop/infrastructure/macos/computer_*",
    "packages/core/realtime/*.go",
    "packages/core/protocol/*.go",
    "apps/orbd/infrastructure/realtime/cascade/*.go",
    "apps/orbd/infrastructure/llm/*.go",
    "scripts/duplex/desktop.py",
    "scripts/duplex/desktop_geometry.py",
    "scripts/duplex/web.py",
)
SPEECH = re.compile(r"^(?:\d+ )?(?:PROMPT voice |HEARD )(.+)")
QUOTED = re.compile(r"""(["'\x60])([a-z0-9-]+)\1""")


def spans(line):
    tokens = re.findall(r"[a-z0-9]+|[\u3400-\u9fff]", line.lower())
    for i, start in enumerate(tokens):
        width = 6 if ord(start[0]) >= 0x3400 else 3
        if i + width <= len(tokens):
            yield " ".join(tokens[i : i + width])


def audit(root):
    folder = root / "docs/quality/duplex"
    tasks = {
        json.loads(line)["task"]
        for line in (folder / "transfer/all.jsonl").read_text().splitlines()
    }
    speech = {
        m[1]
        for p in folder.rglob("*.txt")
        for line in p.read_text().splitlines()
        if (m := SPEECH.match(line))
    }
    phrases = {phrase for words in speech for phrase in spans(words)}
    sources = sorted(
        p
        for pattern in SOURCE
        for p in root.glob(pattern)
        if p.is_file() and not p.name.endswith("_test.go")
    )
    if not sources or not phrases or not tasks:
        raise ValueError("incomplete source or evidence")
    # Short targets can fall below the n-gram cutoff. Compare complete
    # captions separately without requiring them to be quoted literals.
    captions = {
        case["caption"]
        for filename in ("captions.json", "holdout.json")
        for path in (folder / "unseen" / "marks").glob(filename)
        for case in json.loads(path.read_text())
    }
    caption_matches = defaultdict(list)
    matches = defaultdict(list)
    identifiers = defaultdict(list)
    for p in sources:
        for number, line in enumerate(p.read_text().splitlines(), 1):
            at = f"{p.relative_to(root)}:{number}"
            for caption in sorted(captions):
                if caption.casefold() in line.casefold():
                    caption_matches[caption].append(at)
            for phrase in sorted(phrases.intersection(spans(line))):
                matches[phrase].append(at)
            for task in sorted(tasks.intersection(m[2] for m in QUOTED.finditer(line))):
                identifiers[task].append(at)
    return {
        "source_files": len(sources),
        "speech_variants": len(speech),
        "too_short_for_span": sorted(s for s in speech if not any(spans(s))),
        "unique_spans": len(phrases),
        "overlapping_spans": len(matches),
        "task_ids": len(tasks),
        "captions": len(captions),
        "caption_matches": caption_matches,
        "quoted_task_ids": identifiers,
        "overlap": matches,
    }


if __name__ == "__main__":
    print(
        json.dumps(
            audit(Path(__file__).resolve().parents[2]),
            ensure_ascii=False,
            sort_keys=True,
            indent=2,
        )
    )
