"""Score the full interrupted suite and optional real editor trials offline."""

import hashlib
import json
import re
import sys
from collections import Counter
from pathlib import Path

from compare_flows import cohort
from report import expected, load, success, suite_sha256, valid_task_clock
from score_corrections import exact, verdict
from score_deepseek import check_route
from score_phases import timing
from score_playback import summarize
from score_restore import editor


def browser(rows):
    names = sorted(r["task"] for r in rows)
    if hashlib.sha256("\n".join(names).encode()).hexdigest() != suite_sha256:
        raise ValueError("expected one attempt per task in the complete suite")
    seeds = {r["seed"] for r in rows}
    if len(seeds) != 1 or any(
        r.get("view") != "pixels" or "prelude_ms" not in r or not valid_task_clock(r)
        for r in rows
    ):
        raise ValueError("mixed or missing seed, view, primer or clock")
    check_route(rows)

    def group(part):
        # Measure ambiguous feedback without using any phrase as an answer key.
        replies = Counter(r["reply"] for r in part if r.get("reply"))
        common = min(replies, key=lambda s: (-replies[s], s), default=None)
        same = [r for r in part if common and r.get("reply") == common]
        return {
            "attempts": len(part),
            "most_common_reply": {
                "text": common,
                "attempts": len(same),
                "completed": sum(success(r) for r in same),
            },
            "missed": sorted(r["task"] for r in part if not success(r)),
            **summarize({r["task"]: r for r in part}),
        }

    return {
        "seed": seeds.pop(),
        "all": group(rows),
        "workflows": group([r for r in rows if r["task"] in expected]),
        "other": group([r for r in rows if r["task"] not in expected]),
    }


def changed(before, old, replacement, saved):
    # Ignore spacing between tokens and case in the changed record.
    # Other records must stay in place, including equal-valued neighbors.
    original = before.splitlines()
    if original.count(old) != 1:
        raise ValueError("target not unique in the source")
    index = original.index(old)
    actual = saved.splitlines()
    if len(actual) != len(original):
        return False
    value = actual[index]
    actual[index] = old

    def normalize(line):
        return re.findall(r"\d+|[^\W\d_]+|\S", line.casefold())

    return actual == original and normalize(value) == normalize(replacement)


def trial(folder, key, task, reviews):
    before = task["initial"]
    trace = (folder / f"{key}.txt").read_text()
    if re.findall(r"(?m)^\d+ PROMPT voice (.+)$", trace) != task["prompts"]:
        raise ValueError("request changed")
    checks = [exact(folder / f"{key}-start.txt", before.encode())]
    final = folder / f"{key}-end.txt"
    if "old" not in task:
        # A read-only clarification needs positive evidence of the question.
        # Bind a separate semantic review to the specific answer it covered.
        review = reviews.get(key, {})
        replies = re.findall(r"(?m)^\d+ (.+)AUDIO$", trace)
        checks.extend(
            [
                exact(final, before.encode()),
                " INPUT_BEGIN " not in trace,
                review.get("asks_which_entry")
                if replies == [review.get("reply")]
                else None,
            ]
        )
    else:
        try:
            checks.append(
                changed(before, task["old"], task["value"], final.read_text())
            )
        except (OSError, UnicodeError):
            checks.append(None)
        if "interim" in task:
            pending = editor(folder, key + "-pending")
            checks.extend(
                [
                    exact(folder / f"{key}-pending.txt", before.encode()),
                    None
                    if not pending
                    else changed(before, task["old"], task["interim"], pending[2]),
                ]
            )
    result = {"outcome": verdict(*checks)}
    try:
        clocks = timing(trace)
        result.update(
            {
                "reviews": clocks["reviews"],
                "refusals": trace.count(" REVIEW_END false"),
                "cancelled": clocks["cancelled_before_input"],
                "last_request_to_pcm_ms": clocks["latest_end_to_pcm_ms"],
            }
        )
    except (ValueError, KeyError, TypeError):
        pass
    return result


def score(folder):
    rows = load(folder, "all.jsonl")
    data = {"browser": browser(rows)}
    archive = folder.parent / "targets"
    if (archive / "advisory73").is_dir() and data["browser"]["seed"] not in (42, 73):
        runs = [
            cohort(archive / "advisory"),
            cohort(archive / "advisory73", seed=73),
            {r["task"]: r for r in rows},
        ]
        wins = {name: sum(success(run[name]) for run in runs) for name in expected}
        data["wins_across_builds_and_seeds"] = {
            str(n): sorted(name for name in wins if wins[name] == n) for n in range(4)
        }
    native = folder / "native"
    if native.is_dir():
        reviews = json.loads((native / "review.json").read_text())
        for group in ("tasks", "rechecks"):
            tasks = json.loads((native / f"{group}.json").read_text())
            data[group] = {k: trial(native, k, v, reviews) for k, v in tasks.items()}
    return data


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
