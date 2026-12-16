"""Grade stored single-event calendars separately from speech and latency."""

import hashlib
import json
import re
import sys
from datetime import datetime, timedelta
from pathlib import Path
from statistics import median

from score_phases import turn_timing
from score_progress import speech_log

# Intent recorded by the operator before speech synthesis. No model output
# or transcript is an input to the persisted-state comparison.
OFFSETS = {"cal1": 1, "cal2": 1, "cal3": 1, "cal4": 6, "cal5": 7}
STAMP = "%Y%m%dT%H%M%S"


def event(path):
    # This archive uses one floating, local VEVENT with no invitations.
    # Reject extra components instead of ignoring an unintended change.
    lines = re.sub(r"\n[ \t]", "", path.read_text()).splitlines()
    start = lines.index("BEGIN:VEVENT")
    if lines[0] != "BEGIN:VCALENDAR" or lines[-2:] != ["END:VEVENT", "END:VCALENDAR"]:
        raise ValueError("unexpected calendar")
    if any(line.startswith(("BEGIN:", "END:", "METHOD:")) for line in lines[1:start]):
        raise ValueError("unexpected calendar component")
    fields = {}
    for line in lines[start + 1 : -2]:
        key, colon, value = line.partition(":")
        key = key.upper().removesuffix(";VALUE=DATE-TIME").removesuffix(";VALUE=TEXT")
        if not colon or key in fields or key in {"BEGIN", "END"}:
            raise ValueError("unexpected event")
        fields[key] = value
    for key in ("CREATED", "DTSTAMP", "LAST-MODIFIED"):
        fields.pop(key, None)
    if fields.get("CLASS", "PUBLIC") == "PUBLIC":
        fields.pop("CLASS", None)
    if not {"UID", "DTSTART", "DTEND", "SUMMARY", "DESCRIPTION"} <= fields.keys():
        raise ValueError("missing event property")
    return fields


def movement(original, saved, days):
    try:
        expected = event(original)
        for key in ("DTSTART", "DTEND"):
            when = datetime.strptime(expected[key], STAMP) + timedelta(days=days)
            expected[key] = when.strftime(STAMP)
    except (OSError, ValueError):
        return "unresolved"
    try:
        return "completed" if event(saved) == expected else "failed"
    except OSError:
        return "unresolved"
    except ValueError:
        return "failed"


def timings(folder, name):
    log = speech_log(folder, name)
    if not log.rstrip().endswith(" PASS"):
        raise ValueError("incomplete session")
    _, *parts = log.split("PROMPT voice ")
    if not parts or any(part.count(" DONE false") != 1 for part in parts):
        raise ValueError("incomplete response")
    return [turn_timing(part) for part in parts]


def takeover(folder):
    trace = speech_log(folder, "takeover")
    start, last = trace.rsplit(" REVIEW click ", 1)
    stop = re.search(
        r"(?m)^(\d+) REVIEW_END true\n(\d+) STEP click \d+ +user_takeover_or_screen_changed: stop",
        last,
    )
    if not (
        start
        and stop
        and last.startswith("calendar · 17\n")
        and " INPUT_BEGIN " not in last
        and trace.rstrip().endswith(" PASS")
        and (folder / "before.json").read_bytes()
        == (folder / "during.json").read_bytes()
        and (folder / "before.png").read_bytes()
        != (folder / "during.png").read_bytes()
        == (folder / "after.png").read_bytes()
        and (folder / "original.ics").read_bytes()
        == (folder / "takeover.ics").read_bytes()
    ):
        raise ValueError("could not verify the stale review")
    return {
        "blocked_before_input": True,
        "decision_to_stop_ms": int(stop[2]) - int(stop[1]),
    }


def capture(folder):
    digest = hashlib.sha256((folder / "base.jpg").read_bytes()).hexdigest()
    rows = json.loads((folder / "comparison.json").read_text())
    if len(rows) != 8 or any(row["sha256"] != digest for row in rows):
        raise ValueError("different image")
    out = {}
    for bounded, label in [(False, "default"), (True, "bounded")]:
        samples = [row["ms"] for row in rows if row["bounded"] is bounded]
        if len(samples) != 4 or min(samples) <= 0:
            raise ValueError("missing image timing")
        out[label] = median(samples)
    return out


def score(folder):
    results = {
        name: movement(folder / "original.ics", folder / (name + ".ics"), days)
        for name, days in OFFSETS.items()
    }
    diagnostics = {}
    for name in [*OFFSETS, "takeover"]:
        try:
            diagnostics[name] = timings(folder, name)
        except (OSError, ValueError):
            diagnostics[name] = None
    return {
        "reschedules": results,
        "takeover": takeover(folder),
        "capture_median_ms": capture(folder),
        "turns": diagnostics,
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
