"""Offline evidence for supervised edits. Speech is only used for timing."""

import json
import re
import sys
from pathlib import Path

from report import stats
from score_phases import turn_timing
from score_restore import editor


def attempts(folder):
    for name in (
        "first",
        "revised",
        "prefix",
        "schedule",
        "notice",
        "zh",
        "en",
        "paced",
        "fresh",
        "last",
        "draft",
        "settled",
        "rotate",
    ):
        trace = (folder / f"{name}.txt").read_text()
        turns = re.split(r"(?m)(?=^\d+ PROMPT voice )", trace)[1:]
        names = ("rotate", "layout") if name == "rotate" else (name,)
        if not trace.rstrip().endswith(" PASS"):
            raise ValueError("unfinished trace")
        yield from zip(names, turns, strict=True)


def changes(folder, name):
    initial = {
        "schedule": "Agenda.txt",
        "en": "Agenda.txt",
        "zh": "Bulletin.txt",
        "notice": "Bulletin.txt",
        "paced": "Bulletin.txt",
        "fresh": "Stations.txt",
        "rotate": "settled.disk",
        "layout": "rotate.disk",
    }.get(name, "../shader/start.frag")
    before = (folder / initial).read_bytes()
    disk = (folder / f"{name}.disk").read_bytes()
    view = editor(folder, name)
    buffer = (view[2] + "\n").encode() if view else None
    return {
        "disk_changed": disk != before,
        "buffer_matches_disk": None if buffer is None else buffer == disk,
    }


def timing(trace):
    try:
        measured = turn_timing(trace)
    except ValueError:
        return None
    return {
        "reviews": measured["reviews"],
        "declined": trace.count(" REVIEW_END false"),
        "request_end_to_reply_pcm_ms": measured["latest_end_to_pcm_ms"],
        "outside_review_ms": measured["outside_review_ms"],
        "proposal_issues": re.findall(r"(?m)^\d+ PROPOSAL_ISSUE \w+ (\w+)$", trace),
    }


def input_probe(rows):
    result = {}
    for name, delay in (("default", None), ("paced", 60)):
        group = [row for row in rows if row["delay_ms"] == delay]
        result[name] = {
            "full_input": sum(r["input"] == r["observed"] for r in group),
            "dispatch_ms": stats(r["duration_ms"] for r in group),
        }
    return result


def score(folder):
    checks = {}
    clocks = {}
    for name, trace in attempts(folder):
        checks[name] = changes(folder, name)
        clocks[name] = timing(trace)
    return {
        "artifacts": checks,
        "timings": clocks,
        "input": input_probe(
            [
                json.loads(line)
                for line in (folder / "input.jsonl").read_text().splitlines()
            ]
        ),
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
