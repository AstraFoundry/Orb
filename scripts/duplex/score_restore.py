"""Grade application state even when evidence for spoken feedback is missing."""

import json
import sys
from pathlib import Path

from grade_recipe import ingredients
from score_corrections import exact, verdict
from score_phases import recipe, timing


def editor(folder, name):
    try:
        view = json.loads((folder / f"{name}.json").read_text())
        (field,) = [it for it in view["Items"] if it["focused"]]
        if field["role"] != "AXTextArea" or field["truncated"] or view["Dialog"]:
            return None
        return view["App"], view["ID"], field["value"]
    except (OSError, ValueError, KeyError, TypeError):
        return None


def undo(folder, original, prefix):
    pending = prefix + "pending"
    final = prefix + "restored"
    before = editor(folder, original)
    changed = editor(folder, pending)
    after = editor(folder, final)
    try:
        baseline = (folder / f"{original}.txt").read_bytes()
    except OSError:
        return "unresolved"
    target = {"flour": 125, "sugar": 80, "butter": 110, "cocoa": 50}
    return verdict(
        None
        if not before or not changed
        else before[:2] == changed[:2] and ingredients(changed[2]) == target,
        None if not before or not after else before == after,
        exact(folder / f"{pending}.txt", baseline),
        exact(folder / f"{final}.txt", baseline),
    )


def diagnostic(folder, name):
    try:
        text = (folder / f"{name}.txt").read_text()
        clocks = timing(text)
        return {
            "reviews": clocks["reviews"],
            "cancelled": clocks["cancelled_before_input"],
            "from_last_request_ms": clocks["latest_end_to_pcm_ms"],
            "last_step_to_pcm_ms": clocks["last_step_to_pcm_ms"],
            "undo_reviews": text.count(" REVIEW key cmd + z"),
            "marker_receipt": "input_delivered: the editor cleared its change indicator"
            in text,
            "restoration_receipt": "input_delivered: original editor text fully restored"
            in text,
            "save_during_undo": " REVIEW key cmd + s" in text.split("PROMPT voice ")[-1]
            if name != "edit"
            else None,
        }
    except (OSError, ValueError, KeyError, TypeError):
        return None


def score(folder):
    runs = {
        "undo": ("saved", ""),
        "again": ("againstart", "again"),
        "final": ("finalstart", "final"),
        "repeat": ("retrybase", "repeat"),
    }
    results = {name: undo(folder, *args) for name, args in runs.items()}
    return {
        "save": recipe(folder / "saved.txt"),
        "undo": results,
        "completed_undo": sum(r == "completed" for r in results.values()),
        "timings": {name: diagnostic(folder, name) for name in ["edit", *runs]},
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
