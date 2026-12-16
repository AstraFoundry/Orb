"""Separate live results from repeated reviews of recorded documents."""

import json
import re
import sys
from pathlib import Path

from score_plans import assess, summarize
from score_restore import editor

GRID = (
    "diagnose",
    "fit",
    "whole",
    "repair",
    "keyed",
    "focused",
    "slots",
    "preflight",
    "again",
    "lastgrid",
)
CASES = ("slots", "signals", "feedback", "group", "workshops", "tea")


def inputs(folder):
    # Preserve the actual requested words, including a grid request whose
    # subsequent recovery had a second, separate Save instruction.
    for name in CASES:
        path = (
            folder.parent / "plans" if name in {"feedback", "group", "tea"} else folder
        )
        source = {
            "signals": "Lights.svg",
            "workshops": "Workshops.txt",
            "tea": "Tea.txt",
        }.get(name)
        original = path / source if source else folder.parent / "plans/base.disk"
        trace = (path / f"{name}.txt").read_text()
        request = re.findall(r"(?m)^\d+ PROMPT voice (.+)$", trace)[0]
        yield {
            "request": request,
            "before": original.read_text().removesuffix("\n"),
            "after": editor(path, name)[2],
        }


def checks(folder, filename, order):
    log = (folder / filename).read_text()
    if not log.rstrip().endswith("PASS"):
        raise ValueError("unfinished review run")
    lines = re.findall(r"(?m)^DECISION (\d+) (\w+) (?:(\w+) )?(\d+)$", log)
    decisions = {n: [] for n in CASES}
    for at, (name, (i, status, detail, duration)) in enumerate(
        zip(order, lines, strict=True), 1
    ):
        if int(i) != at:
            raise ValueError("missing review")
        decisions[name].append(
            {"action": status, "reason": detail or None, "ms": int(duration)}
        )
    return decisions


def score(folder):
    records = json.loads((folder / "reviews.json").read_text())
    base = (folder.parent / "plans/base.disk").read_bytes()
    trials = {}
    for name in (*GRID, *records):
        trace = (folder / f"{name}.txt").read_text()
        if not trace.rstrip().endswith(" PASS"):
            raise ValueError("unfinished trial")
        disk = (folder / f"{name}.disk").read_bytes()
        field = editor(folder, name)
        value = field[2] if field else None
        if name in GRID:
            before = base
            result = "fail" if disk == base else "render review required"
        else:
            review = records[name]
            before = (folder / review["source"]).read_bytes()
            result = assess(before, disk, value, review)
        trials[name] = {
            "result": result,
            "saved_change": disk != before,
            "buffer_changed": None
            if value is None
            else value != before.decode().removesuffix("\n"),
            "rejections": re.findall(r"(?m)^\d+ PLAN_REJECT (.+)$", trace),
            "lengths": [
                int(n) for n in re.findall(r"(?m)^\d+ PLAN_LENGTH (\d+)$", trace)
            ],
            "draft_checks": trace.count(" PLANNER check_draft"),
            **summarize(trace),
        }
    return {
        "live": trials,
        "replay": {
            "initial": checks(folder, "trial.txt", CASES),
            "amendments": checks(folder, "amendments.txt", CASES + CASES[::-1]),
            "read_only": checks(folder, "judgments.txt", CASES + CASES[::-1] + CASES),
        },
    }


if __name__ == "__main__":
    folder = Path(sys.argv[1])
    if sys.argv[2:] == ["--inputs"]:
        for item in inputs(folder):
            print(json.dumps(item, ensure_ascii=False))
    else:
        print(json.dumps(score(folder), indent=2))
