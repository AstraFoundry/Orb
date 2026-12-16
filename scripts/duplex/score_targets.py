"""Separate completion, label recovery, timing and spoken claims."""

import json
import sys
from pathlib import Path

from compare_flows import cohort
from report import stats, success
from score_fields import issues, results
from score_formatting import browser
from score_playback import final_audio, paired_results
from score_progress import transitions

# Freeze the seed-42 archive available when the feedback was proposed.
HISTORY = [
    "capture/browser",
    "capture/final",
    "capture/readback",
    "corrections/browser",
    "documents/jump",
    "documents/style",
    "documents/travel",
    "editing/context",
    "editing/guarded",
    "editing/input",
    "editing/scroll",
    "fields/full",
    "fields/recheck",
    "fields/save",
    "formatting/controls",
    "formatting/pixels",
    "navigation/candidate",
    "navigation/confirm",
    "navigation/cycles",
    "progress/loops0",
    "progress/loops1",
    "progress/loops2",
    "progress/loops3",
    "progress/loops4",
    "progress/loops5",
    "progress/validation",
    "switches/browser",
    "switches/covered",
    "targets/retry",
    "vision/regression",
]


def repeated_after_returns(actions):
    # Receipt IDs identify views locally. This is an offline indicator,
    # independent of whether the runtime provided a hint to the model.
    departed, inputs = set(), set()
    returns = 0
    previous = None
    for a in actions or []:
        if a["status"].rstrip(":") != "input_delivered" or a["op"] not in {
            "click",
            "double_click",
            "right_click",
            "scroll_up",
            "scroll_down",
            "drag",
        }:
            if a["status"] != "observed" or a.get("after") != previous:
                returns = 0
            continue
        before, after = a["before"], a["after"]
        pair = (before, a["input"])
        if returns >= 3 and pair in inputs:
            return True
        returns = returns + 1 if before != after and after in departed else 0
        departed.add(before)
        inputs.add(pair)
        previous = after
    return False


def repeats(rows):
    return results(
        {k: r for k, r in rows.items() if repeated_after_returns(r["actions"])}
    )


def history(root):
    episodes = {}
    for name in HISTORY:
        rows = cohort(root / name)
        transitions(rows.values())
        episodes.update({f"{name}/{task}": r for task, r in rows.items()})
    return {
        "attempts": len(episodes),
        "completed": results(episodes)["completed"],
        "repeat_after_returns": repeats(episodes),
    }


def bindings(rows):
    # A valid input after a rejection can still miss the requested outcome.
    # Diagnostics do not contain raw proposals or a clock, so do not infer
    # that a later delivery corrected that specific rejection.
    affected = {}
    stopped = {}
    for name, row in rows.items():
        reasons = {item["reason"] for item in row.get("proposal_issues") or []}
        if "label_mismatch" in reasons:
            affected[name] = row
        if "target_limit" in reasons:
            stopped[name] = row
    return {"mismatch": results(affected), "limit": sorted(stopped)}


def run(folder, *, seed=42):
    rows, stats = browser(folder, "pixels", seed=seed)
    return rows, {
        "outcomes": results(rows),
        "bindings": bindings(rows),
        "repeat_after_returns": repeats(rows),
        "inputs": issues(rows),
        "timings_and_claims": stats,
    }


def across_seeds(a, b):
    if a.keys() != b.keys() or any(a[k]["seed"] == b[k]["seed"] for k in a):
        raise ValueError("expected identical task lists with distinct seeds")
    first = {k for k in a if success(a[k])}
    second = {k for k in b if success(b[k])}
    rows = [*a.values(), *b.values()]
    return {
        "attempts": len(rows),
        "completed": len(first) + len(second),
        "both": sorted(first & second),
        "one": sorted(first ^ second),
        "neither": sorted(a.keys() - (first | second)),
        "final_pcm_ms": stats(
            t - r["speech_end"] for r in rows if (t := final_audio(r)) is not None
        ),
        "dispatched": sum(
            "input" in action for r in rows for action in r["actions"] or []
        ),
    }


def score(folder):
    old, baseline = run(folder.parent / "fields/recheck")
    new, retry = run(folder / "retry")
    # Unseen variants are a separate cohort. Never pair unlike seeds.
    alternate, variants = run(folder / "variants", seed=73)
    warned, advisory = run(folder / "advisory")
    other, advisory73 = run(folder / "advisory73", seed=73)
    return {
        "retry_across_seeds": across_seeds(new, alternate),
        "advisory_across_seeds": across_seeds(warned, other),
        "baseline": baseline,
        "retry": retry,
        "variants": variants,
        "advisory": advisory,
        "advisory73": advisory73,
        "retry_vs_baseline": paired_results(old, new),
        "advisory_vs_retry": paired_results(new, warned),
        "advisory73_vs_variants": paired_results(alternate, other),
        "history": history(folder.parent),
        "prior_limit_subset": results(
            {name: new[name] for name in baseline["bindings"]["limit"]}
        ),
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
