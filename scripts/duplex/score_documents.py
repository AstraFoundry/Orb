"""Score observed task results. All answer reviews are offline and semantic."""

import json
import math
import re
import sys
from operator import eq, gt, lt
from pathlib import Path

from compare_flows import cohort
from report import load, success
from score_corrections import exact, interaction, verdict
from score_deepseek import check_route
from score_formatting import browser, formatted
from score_playback import paired_results
from score_progress import speech_log


def readback(session, traces):
    # Reviewers record only the requested facts. The time is part of the
    # question in the last two trials, so repeating it earns no extra credit.
    source = (session / "original.txt").read_bytes()
    days = re.split(r"(?m)^Day \d+$", source.decode())[1:]
    entries = [
        [re.split(r"\s{2,}", line) for line in day.splitlines() if line.strip()]
        for day in days
    ]
    if len(days) != 9 or any(len(day) != 16 for day in entries):
        raise ValueError("incomplete schedule")
    last = entries[-1][-1]
    expected = {
        "schedule": last,
        "jump": last,
        "redirect": entries[-1][0][1:],
        "start": entries[0][1][1:],
    }
    reviews = json.loads((session / "answers.json").read_text())
    if set(reviews) != set(expected):
        raise ValueError("one independent answer review required per trial")

    def reviewed(name, target):
        # Keep labels attached to the reply the reviewer saw. New wording
        # needs its own review, even if the filename stayed the same.
        replies = re.findall(r"(?m)^\d+ (.+)AUDIO$", traces[name])
        if replies != [reviews[name]["reply"]]:
            return None
        return reviews[name]["facts"] == target

    def position(name):
        try:
            view = json.loads((session / (name + ".json")).read_text())
            if view["App"] == "gnome-text-editor":
                (bar,) = [i for i in view["Items"] if i.get("scroll_y")]
                offset = float(bar["value"].split()[0])
                return offset if math.isfinite(offset) else None
        except (OSError, KeyError, TypeError, ValueError, IndexError, AttributeError):
            return None
        return None

    def moved(before, after, direction):
        x, y = position(before), position(after)
        if x is None or y is None:
            return None
        # Ignore subpixel jitter from GTK animation.
        return direction(round(x), round(y))

    front, back, stay, top = "home2", "result2", "result3", "result4"
    # The request to stay in place superseded a pending scroll. An input
    # followed by an undo would leave the same view but violate this request.
    redirect = traces["redirect"]
    no_input = not re.search(
        r"(?m)^\d+ STEP \w+ \d+ .*(?:input_delivered|edit_verified|delivery_unknown|edit_not_verified)",
        redirect,
    )
    checks = {
        "schedule": [moved("firstview", "endview", lt)],
        "jump": [moved(front, back, lt)],
        "redirect": [moved(back, stay, eq), no_input],
        "start": [
            moved(stay, top, gt),
            moved(front, top, eq),
        ],
    }
    # A shared disk checkpoint follows jump and redirect.
    return {
        name: verdict(
            reviewed(name, target),
            *checks[name],
            exact(
                session / ("after-start.txt" if name == "start" else "end.txt"), source
            ),
        )
        for name, target in expected.items()
    }


def native(session):
    traces = {
        name: speech_log(session, name)
        for name in ("schedule", "jump", "redirect", "start", "writer", "retry")
    }
    tasks = readback(session, traces)
    writer = {
        name: verdict(formatted(session / file, "Friday", "bold"))
        for name, file in (("writer", "unsaved.odt"), ("retry", "saved.odt"))
    }

    def summarize(outcomes):
        return {
            "attempts": len(outcomes),
            **{
                k: list(outcomes.values()).count(k)
                for k in ("completed", "failed", "unresolved")
            },
            "trials": {
                name: {"result": result, **interaction(traces[name], "scroll_up")}
                for name, result in outcomes.items()
            },
        }

    return {"schedule": summarize(tasks), "writer": summarize(writer)}


def probe(folder):
    rows = load(folder, "probe-*.jsonl")
    check_route(rows)
    tasks = ("form-sequence", "social-media", "text-editor")
    if sorted((r["task"], r["seed"]) for r in rows) != [
        (t, s) for t in tasks for s in (9, 42)
    ]:
        raise ValueError("expected two seeds per probe")
    return {task: sum(success(r) for r in rows if r["task"] == task) for task in tasks}


def score(folder):
    previous = cohort(folder.parent / "formatting/pixels")
    runs = {}
    wins = {task: 0 for task in previous}
    for name in ("travel", "jump", "style"):
        rows, metrics = browser(folder / name, "pixels")
        runs[name] = metrics | {"vs_previous": paired_results(previous, rows)}
        for task, row in rows.items():
            wins[task] += success(row)
        previous = rows
    return {
        "native": native(folder / "session"),
        "browser": runs,
        "wins_across_builds": {
            str(n): sorted(task for task, count in wins.items() if count == n)
            for n in range(4)
        },
        "probes": {
            name: probe(folder / "probes" / name)
            for name in ("initial", "styled", "feedback")
        },
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
