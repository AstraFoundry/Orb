"""Compare stored edits and interrupted replacements independently of receipts."""

import json
import re
import sys
from pathlib import Path

from grade_recipe import saved_amounts
from score_corrections import verdict
from score_phases import timing
from score_restore import undo


def interaction(folder, name):
    try:
        trace = (folder / f"{name}.txt").read_text()
        times = timing(trace)
        sizes = re.findall(r"(?m)^\d+ RANGE_BYTES (\d+) (\d+)$", trace)
        return {
            "reviews": times["reviews"],
            "undo_reviews": trace.count(" REVIEW key cmd + z"),
            "cancelled": times["cancelled_before_input"],
            "from_first_request_ms": times["first_end_to_pcm_ms"],
            "from_last_request_ms": times["latest_end_to_pcm_ms"],
            "last_step_to_pcm_ms": times["last_step_to_pcm_ms"],
            "outside_review_ms": times["outside_review_ms"],
            "replacements_bytes": [[int(a), int(b)] for a, b in sizes] or None,
            "invalid_input_requests": trace.count(" invalid_step:"),
            "refusals": trace.count(" REVIEW_END false"),
            "marker_receipt": "input_delivered: the editor cleared its change indicator"
            in trace,
        }
    except (OSError, ValueError, TypeError, KeyError):
        return None


def score(folder):
    previous = folder.parent / "restore"
    repeat = {
        "previous": (previous, "repeat", "retrybase"),
        "direct": (folder, "direct", "directstart"),
        "guided": (folder, "guided", "guidedstart"),
    }
    original = {"flour": 125, "butter": 110, "sugar": 45, "cocoa": 45}
    target = original | {"cocoa": 50}
    saved = ("duplicate", "second")
    return {
        "undo": {
            label: undo(root, start, name)
            for label, (root, name, start) in repeat.items()
        },
        "saved": {
            name: verdict(
                saved_amounts(folder / f"{name}start.txt", original),
                saved_amounts(folder / f"{name}saved.txt", target),
            )
            for name in saved
        },
        "timing": {
            label: interaction(root, name) for label, (root, name, _) in repeat.items()
        }
        | {name: interaction(folder, name) for name in saved},
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
