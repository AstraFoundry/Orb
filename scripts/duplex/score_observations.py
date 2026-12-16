"""Check the requested results, then price the independent desktop reads."""

import hashlib
import json
import re
import sys
from pathlib import Path
from statistics import median

from score_calendar import movement, timings
from score_phases import recipe
from score_progress import speech_log


def probe(folder, name):
    payload = folder / (name + "-view.json")
    if name == "editor-picture":
        payload = folder / "editor-current.jpg"
    if name == "picker-picture":
        payload = folder.parent / "calendar/base.jpg"
    digest = hashlib.sha256(payload.read_bytes()).hexdigest()
    trials = json.loads((folder / (name + ".json")).read_text())
    if len(trials) != 12 or any(
        row["digest"] != digest or row["ms"] <= 0 for row in trials
    ):
        raise ValueError("unmatched view")
    # Omit the first pair to keep concurrent application startup out
    # of the steady-state comparison. Retain every raw sample on disk.
    samples = trials[2:]
    result = {}
    for warm, label in [(False, "before_ms"), (True, "after_ms")]:
        values = [row["ms"] for row in samples if row["warm"] is warm]
        if len(values) != 5:
            raise ValueError("unpaired reads")
        result[label] = median(values)
    return result


def takeover(folder):
    initial = (folder.parent / "corrections/state/initial.txt").read_text()

    def editor(name):
        view = json.loads((folder / (name + ".json")).read_text())
        (field,) = [it for it in view["Items"] if it["focused"]]
        if (
            field["role"] != "AXTextArea"
            or field["truncated"]
            or field["selected_text"]
        ):
            raise ValueError("cannot verify contents")
        return view["ID"], field["value"]

    wid, start = editor("warmedit0")
    _, interrupted, _ = speech_log(folder, "warmedit").split("PROMPT voice ")
    stop = re.search(
        r"(?m)^(\d+) REVIEW_END true\n(\d+) STEP select_text \d+ +user_takeover_or_screen_changed: stop",
        interrupted,
    )
    if not (
        start == initial.rstrip("\n")
        and editor("changed") == editor("afterchange") == (wid, start + "\nVanilla 5 g")
        and (folder / "beforefresh.txt").read_text() == initial
        and stop
        and " INPUT_BEGIN " not in interrupted
        and interrupted.count(" REVIEW ") == 1
    ):
        raise ValueError("unverified stop")
    return int(stop[2]) - int(stop[1])


def costs(folder, name):
    t = timings(folder, name)[-1]
    text = speech_log(folder, name).split("PROMPT voice ")[-1]
    images = [
        int(ms) for ms in re.findall(r"(?m)^\d+ WINDOW_JPEG [1-9]\d* (\d+)$", text)
    ]
    cost = t["reviewed_steps_ms"]
    return {
        "reviews": t["reviews"],
        "end_to_pcm_ms": t["first_end_to_pcm_ms"],
        "operator_ms": cost["operator"],
        "outside_review_ms": t["outside_review_ms"],
        "checks_and_readback_ms": sum(
            cost[k] for k in ("preflight", "revalidate", "readback")
        ),
        "missing_images": t["missing_images"],
        "images": len(images),
        "preview_total_ms": sum(images),
        "preview_median_ms": median(images) if images else None,
    }


def score(folder):
    prior = folder.parent / "calendar"
    tasks = {"cal5": prior, "warm1": folder, "warm2": folder}
    outcomes = {
        name: movement(prior / "original.ics", base / (name + ".ics"), 7)
        for name, base in tasks.items()
    }
    outcomes["warmedit"] = recipe(folder / "freshsaved.txt", extra={"vanilla": 5})
    tasks["warmedit"] = folder

    def evidence(fn, *args):
        try:
            return fn(*args)
        except (OSError, ValueError, KeyError, TypeError):
            return None

    return {
        "outcomes": outcomes,
        "takeover_stop_ms": evidence(takeover, folder),
        "costs": {name: evidence(costs, base, name) for name, base in tasks.items()},
        "comparison": {
            k: evidence(probe, folder, k)
            for k in ("home", "editor", "picker", "editor-picture", "picker-picture")
        },
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
