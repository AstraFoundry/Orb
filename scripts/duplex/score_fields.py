"""Score independent outcomes first. Keep rejected proposals separate from input."""

import json
import re
import sys
import xml.etree.ElementTree as ET
from collections import Counter
from pathlib import Path
from zipfile import BadZipFile, ZipFile

from compare_flows import cohort
from report import load, success, valid_task_clock
from score_corrections import interaction, verdict
from score_deepseek import check_route
from score_formatting import browser
from score_playback import paired_results
from score_progress import speech_log


def results(rows):
    wins = sorted(k for k, r in rows.items() if success(r))
    return {"attempts": len(rows), "completed": len(wins), "wins": wins}


def issues(rows):
    counts = Counter()
    affected = Counter()
    sent = 0
    no_input = []
    lost = {}
    for task, row in rows.items():
        codes = []
        for item in row.get("proposal_issues") or []:
            if (
                not {"op", "reason"}
                <= item.keys()
                <= {"op", "reason", "label", "destination"}
            ):
                raise ValueError("unexpected proposal data")
            codes.append(item["reason"])
        counts.update(codes)
        affected.update(set(codes))
        actions = row.get("actions") or []
        inputs = [a for a in actions if "input" in a]
        if not inputs:
            no_input.append(task)
        sent += len(inputs)
        lost_views = sum(
            a["status"].rstrip(":") == "window_changed_after_input" for a in inputs
        )
        if lost_views:
            lost[task] = row
        if lost_views != codes.count("lost_view"):
            raise ValueError("dispatch and lost-view counts disagree")
    return {
        "dispatched": sent,
        "without_input": sorted(no_input),
        "lost_view": results(lost),
        "events": dict(sorted(counts.items())),
        "affected_tasks": dict(sorted(affected.items())),
    }


def probe(folder, expected):
    rows = load(folder, "probe-*.jsonl")
    by_name = {r["task"]: r for r in rows}
    if len(rows) != len(expected) or set(by_name) != expected:
        raise ValueError("missing or duplicate focused trial")
    check_route(rows)
    if any(
        r["seed"] != 42
        or r.get("view") != "pixels"
        or "prelude_ms" not in r
        or "steps" in r
        or not valid_task_clock(r)
        for r in rows
    ):
        raise ValueError("unexpected focused run")
    return by_name


def paragraphs(content):
    # A serializer may split the same paragraph into runs or reorder
    # attributes. Only the original paragraph text needs to survive.
    text = "{urn:oasis:names:tc:opendocument:xmlns:text:1.0}"
    return [
        "".join(e.itertext())
        for e in ET.fromstring(content).iter()
        if e.tag in {text + "p", text + "h"}
    ]


def saved(path, original, *, titles=("spring review",), subject="budget"):
    # Compare the persisted ODF, independently of the transcript, the
    # approval log and whether the assistant sounded confident.
    try:
        with ZipFile(path) as doc:
            if (
                doc.namelist().count("content.xml") != 1
                or doc.namelist().count("meta.xml") != 1
            ):
                return "unresolved"
            body = paragraphs(doc.read("content.xml"))
            meta = ET.fromstring(doc.read("meta.xml"))
    except (OSError, KeyError, BadZipFile, ET.ParseError):
        return "unresolved"
    ns = "{http://purl.org/dc/elements/1.1/}"
    values = {
        key: [" ".join((e.text or "").split()).casefold() for e in meta.iter(ns + key)]
        for key in ("title", "subject", "description", "creator")
    }
    return verdict(
        body == original,
        len(values["title"]) == 1 and values["title"][0] in titles,
        {k: v for k, v in values.items() if k != "title"}
        == {
            "subject": [subject],
            "description": [],
            "creator": [],
        },
        not list(meta.iter("{urn:oasis:names:tc:opendocument:xmlns:meta:1.0}keyword")),
    )


def session_times(turn):
    metrics = interaction("PROMPT voice " + turn)
    # A REVIEW marks issuance. STEP marks completion, including time
    # spent by the operator and the host. No exact human click clock.
    pending = None
    spans = []
    after_save = []
    last = None
    for line in turn.splitlines():
        if m := re.match(r"^(\d+) REVIEW (.+)", line):
            if pending is not None:
                raise ValueError("overlapping reviews")
            pending = (int(m[1]), m[2])
        if m := re.match(r"^(\d+) STEP (\w+) .+", line):
            if pending is None or m[2] in {"prime", "observe"}:
                continue
            if not pending[1].startswith(m[2] + " "):
                raise ValueError("unpaired review")
            spans.append(int(m[1]) - pending[0])
            if last is not None:
                after_save.append(m[2])
            if (
                pending[1].partition(" · ")[0] in {"key cmd + s", "click Save"}
                and " input_delivered" in line
            ):
                last = int(m[1])
            pending = None
    if pending or len(spans) != metrics["reviews"] or any(t < 0 for t in spans):
        raise ValueError("incomplete review timings")
    pcm = re.search(r"(?m)^(\d+) .+AUDIO$", turn)
    return {
        "reviews": len(spans),
        "review_to_step_total_ms": sum(spans),
        "first_review_ms": metrics["first_review_ms"],
        "reply_pcm_ms": metrics["reply_pcm_ms"],
        "reviews_after_save": len(after_save) if last is not None else None,
        "save_step_to_reply_ms": int(pcm[1]) - last
        if pcm and last is not None
        else None,
    }


def writer(folder):
    with ZipFile(folder / "before.odt") as doc:
        original = paragraphs(doc.read("content.xml"))
        if not original:
            raise ValueError("no original paragraphs")
    attempts = {}
    for trace, names in [
        ("writer", ["first"]),
        ("repeat", ["second", "recovered"]),
        ("third", ["third"]),
        ("last", ["last", "guided"]),
    ]:
        log = speech_log(folder, trace)
        if not log.rstrip().endswith(" PASS"):
            raise ValueError("incomplete session")
        turns = log.split("PROMPT voice ")[1:]
        for name, turn in zip(names, turns, strict=True):
            attempts[name] = {
                "result": saved(folder / (name + ".odt"), original),
                **session_times(turn),
            }
    primary = [attempts[k]["result"] for k in ("first", "second", "third", "last")]
    return {
        "first_attempts": len(primary),
        "completed": primary.count("completed"),
        "failed": primary.count("failed"),
        "unresolved": primary.count("unresolved"),
        "recovered": sum(
            attempts[k]["result"] == "failed" and attempts[v]["result"] == "completed"
            for k, v in [("second", "recovered"), ("last", "guided")]
        ),
        "trials": attempts,
    }


def score(folder):
    prior = folder.parent / "switches"
    history = json.loads((prior / "report.json").read_text())["wins_in_five_runs"]
    difficult = set(history["0"])
    subset = difficult - {"login-user", "login-user-popup"}
    previous = cohort(prior / "covered")
    early, first = browser(folder / "full", "pixels")
    middle, second = browser(folder / "save", "pixels")
    rows, regression = browser(folder / "recheck", "pixels")
    probes = {}
    for name in ("baseline", "revised"):
        attempts = probe(folder / name, subset)
        probes[name] = results(attempts) | {"diagnostics": issues(attempts)}
    return {
        "writer": writer(folder / "writer"),
        "primary": results(rows),
        "earlier": {
            "primary": results(early),
            "vs_previous": paired_results(previous, early),
            "regression": first,
            "diagnostics": issues(early),
        },
        "save": {
            "primary": results(middle),
            "vs_previous": paired_results(early, middle),
            "regression": second,
            "diagnostics": issues(middle),
        },
        "previously_unsolved": results({k: rows[k] for k in difficult}),
        "previously_consistent": results({k: rows[k] for k in history["5"]}),
        "feedback": regression.pop("outcomes"),
        "vs_previous": paired_results(middle, rows),
        "diagnostics": issues(rows),
        "regression": regression,
        "focused": probes,
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
