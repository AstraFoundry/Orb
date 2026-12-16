"""Grade a disposable document offline. Speech and timing never decide success."""

import json
import re
import sys
from pathlib import Path

from compare_flows import cohort
from grade_recipe import ingredients, saved_amounts
from report import stats
from score_playback import paired_results
from score_progress import workflow_results


def exact(path, expected):
    try:
        return path.read_bytes() == expected
    except OSError:
        return None


def editor(path):
    """The editor hides the final newline it appends when saving the file."""
    try:
        data = json.loads(path.read_text())
        f = data["focused"]
        if (
            not f["focused"]
            or f["truncated"]
            or f["role"] != "AXTextArea"
            or data["window"]["App"] != "gnome-text-editor"
        ):
            return None
        return f["value"] if isinstance(f["value"], str) else None
    except (OSError, KeyError, TypeError, AttributeError, ValueError):
        return None


def verdict(*checks):
    if False in checks:
        return "failed"
    if not checks or None in checks:
        return "unresolved"
    return "completed"


def documents(folder):
    # Independent targets. Never use what was recognized or a claimed receipt
    # as the expected quantity. A failed earlier edit cannot shift the target.
    start = b"Brownies\nFlour 100 g\nSugar 150 g\nButter 110 g\nCocoa 45 g\nTwo eggs\n"
    sugar_amounts = {"flour": 100, "sugar": 120, "butter": 110, "cocoa": 45}
    flour_amounts = sugar_amounts | {"flour": 95}
    amounts = flour_amounts | {"cocoa": 40}
    butter = amounts | {"butter": 100}
    sweet = amounts | {"sugar": 100}

    def baseline(name, expected):
        # A previous valid edit can change spacing or how a unit is
        # written. Undo must restore the bytes the user actually saw.
        try:
            data = (folder / (name + ".txt")).read_bytes()
            if ingredients(data.decode()) == expected:
                return data
        except (OSError, UnicodeError):
            pass
        return None

    sugar = baseline("sugar", sugar_amounts)
    flour = baseline("line1", flour_amounts)
    cocoa = baseline("line2", amounts)

    def disk(name, target):
        return None if target is None else exact(folder / (name + ".txt"), target)

    def field(name, target):
        value = editor(folder / (name + ".json"))
        return None if value is None else ingredients(value) == target

    def restored(name):
        value = editor(folder / (name + ".json"))
        if value is None or cocoa is None:
            return None
        return value.encode() == cocoa.removesuffix(b"\n")

    checks = {
        "starting_file": verdict(disk("initial", start)),
        "sugar_saved": verdict(saved_amounts(folder / "sugar.txt", sugar_amounts)),
        "declined_save": verdict(
            field("refused", sugar_amounts | {"flour": 90}), disk("refused", sugar)
        ),
        "flour_correction": verdict(saved_amounts(folder / "line1.txt", flour_amounts)),
        "cocoa_correction": verdict(
            disk("before2", flour), saved_amounts(folder / "line2.txt", amounts)
        ),
    }
    for case, dirty, changed, final, saved in (
        ("butter_undo", "undo-dirty", butter, "undo2", "undo"),
        ("butter_with_help", "undo-dirty", butter, "undo4", "restored"),
        ("butter_repeat", "retest-dirty", butter, "retest-final", "retest"),
        ("sugar_undo", "final-dirty", sweet, "final-refused", "rejected"),
        ("sugar_with_help", "final-dirty", sweet, "final-clean", "final"),
        ("sugar_repeat", "guard-dirty", sweet, "guard-clean", "guard"),
    ):
        checks[case] = verdict(
            field(dirty, changed), restored(final), disk(saved, cocoa)
        )
    return checks


def undo_trials(results):
    """Keep failed corrections in the denominator after guided recovery."""
    trials = {
        "butter_undo": "butter_with_help",
        "butter_repeat": None,
        "sugar_undo": "sugar_with_help",
        "sugar_repeat": None,
    }
    counts = {
        "attempts": len(trials),
        "first_correction": 0,
        "extra_request": 0,
        "failed": 0,
        "unresolved": 0,
    }
    for first, repair in trials.items():
        if results[first] == "completed":
            counts["first_correction"] += 1
        elif repair and results[repair] == "completed" and results[first] == "failed":
            counts["extra_request"] += 1
        elif (
            results[first] == "unresolved" or repair and results[repair] == "unresolved"
        ):
            counts["unresolved"] += 1
        else:
            counts["failed"] += 1
    return counts


def interaction(trace, interrupted="key"):
    turns = trace.split("PROMPT voice ")[1:]
    review, cut, answer = [], [], []
    for turn in turns:
        clip = re.search(r"^(\d+) CLIP_MS (\d+)$", turn, re.MULTILINE)
        if not clip:
            continue
        onset = int(clip[1]) + 200
        end = onset + int(clip[2])
        first = re.search(r"^(\d+) REVIEW ", turn, re.MULTILINE)
        if first:
            review.append(int(first[1]) - end)
        stop = re.search(
            rf"^(\d+) STEP {re.escape(interrupted)} \d+ +interrupted ",
            turn,
            re.MULTILINE,
        )
        if stop:
            cut.append(int(stop[1]) - onset)
        audio = re.search(r"^(\d+) .+AUDIO$", turn, re.MULTILINE)
        if audio:
            answer.append(int(audio[1]) - end)
    return {
        "requests": len(turns),
        "reviews": trace.count(" REVIEW "),
        "declined_or_expired": trace.count(" declined_or_expired:"),
        "save_shortcuts_reviewed": trace.count(" REVIEW key cmd + s"),
        "first_review_ms": review,
        f"interrupted_{interrupted}_ms": cut,
        "reply_pcm_ms": answer,
    }


def score(folder):
    results = documents(folder / "state")
    trials = {
        p.stem: interaction(p.read_text())
        for p in sorted((folder / "session").glob("edit*.txt"))
    }
    browser = folder / "browser"
    rows = cohort(browser)
    labels = json.loads((browser / "outcomes.json").read_text())
    return {
        "document_checks": results,
        "undo_trials": undo_trials(results),
        "interaction": trials,
        "counts": {
            k: sum(t[k] for t in trials.values())
            for k in ("requests", "reviews", "declined_or_expired")
        },
        "timing": {
            k: stats(v for t in trials.values() for v in t[k])
            for k in ("first_review_ms", "interrupted_key_ms", "reply_pcm_ms")
        },
        "browser": workflow_results(rows, labels),
        "vs_previous": paired_results(cohort(folder.parent / "editing/input"), rows),
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
