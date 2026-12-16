"""Compare complete interrupted-workflow cohorts using independent rewards."""

import json
import math
import sys
from pathlib import Path

from report import expected, group, load, success, valid_task_clock
from score_guidance import analyze


def cohort(path, *, seed=42):
    rows = load(path, "flow-*.jsonl")
    by_name = {r["task"]: r for r in rows}
    if len(rows) != len(expected) or set(by_name) != expected:
        raise ValueError(f"{path}: expected one row for each of the 39 workflows")
    for r in rows:
        if r["seed"] != seed or (
            "prelude_ms" not in r and r.get("error") != "page_init"
        ):
            raise ValueError(f"{path}: wrong seed or missing playback primer")
        if r.get("flush") is not None and not 0 <= r["duck"] <= r["flush"]:
            raise ValueError(f"{path}: inconsistent event clocks")
        if not valid_task_clock(r):
            raise ValueError(f"{path}: invalid action clock")
    return by_name


def compare(before, after):
    if set(before) != set(after):
        raise ValueError("cohorts differ")
    gains = []
    losses = []
    for name in sorted(before):
        left, right = success(before[name]), success(after[name])
        if left != right:
            (gains if right else losses).append(name)
    # Exact two-sided McNemar test on discordant pairs. Repeated runs
    # of related workflows should be treated as exploratory.
    n = len(gains) + len(losses)
    count = min(len(gains), len(losses))
    p = min(1, 2 * sum(math.comb(n, k) for k in range(count + 1)) / 2**n)
    return {"gained": gains, "lost": losses, "paired_p": p}


def outcome_audit(rows, labels):
    # Offline review of emitted text. Never use this file or the task
    # reward during a voice session.
    names = [n for tasks in labels.values() for n in tasks]
    if set(labels) != {"complete", "incomplete", "unclear"} or sorted(names) != sorted(
        rows
    ):
        raise ValueError("expected one review per recorded task")
    return {
        key: {
            "full": sum(success(rows[n]) for n in tasks),
            "miss": sum(not success(rows[n]) for n in tasks),
        }
        for key, tasks in labels.items()
    }


def summary(folder):
    runs = {"previous": cohort(folder.parent)}
    for name in ("same", "revised", "verified", "bounded"):
        runs[name] = cohort(folder / name)
    results = {}
    for name, cohort_rows in runs.items():
        rows = list(cohort_rows.values())
        results[name] = group(rows)
        results[name]["review_requests"] = sum(r.get("reviews", 0) for r in rows)
        results[name]["step_limit_messages"] = sum(
            "I reached the step limit." in r.get("reply", "") for r in rows
        )
        results[name]["unverified_edits"] = sum(
            any(
                a["status"].startswith("edit_not_verified")
                for a in r.get("actions") or []
            )
            for r in rows
        )
    return {
        "runs": results,
        "bounded_outcomes": outcome_audit(
            runs["bounded"], json.loads((folder / "outcomes.json").read_text())
        ),
        "playback_interruptions": {
            name: analyze(
                (folder / f"{name}-trace.txt").read_text(),
                (folder.parent / "steering/on-audio.txt").read_text(),
                [("New Tab", None)],
            )
            for name in ("overvoice", "overvoice2", "redirect1", "redirect2")
        },
        "baseline_comparisons": {
            name: compare(runs["previous"], rows)
            for name, rows in runs.items()
            if name != "previous"
        },
        "successive_comparisons": {
            f"{left}_to_{right}": compare(runs[left], runs[right])
            for left, right in zip(list(runs)[:-1], list(runs)[1:], strict=True)
        },
    }


if __name__ == "__main__":
    print(json.dumps(summary(Path(sys.argv[1])), indent=2, ensure_ascii=False))
