"""Grade stored slides independently of speech, approvals and provider replies."""

import json
import re
import sys
import xml.etree.ElementTree as ET
from pathlib import Path
from zipfile import BadZipFile, ZipFile

from grade_chart import chart
from score_corrections import interaction, verdict
from score_fields import session_times
from score_progress import speech_log

# Targets are fixed by the operator's requests. A spoken change made
# during approval belongs to the original task. A later retry does not.
TARGETS = {
    "region": "b",
    "change": "b",
    "revise": "l",
    "final": "l",
    "top": "t",
    "repeat": "t",
}


def saved(path, before, expected):
    try:
        after = chart(path)
        with ZipFile(path) as doc:
            plot = ET.fromstring(doc.read("ppt/charts/chart1.xml"))
        overlay = plot.find(".//{*}legend/{*}overlay")
        clear = overlay is None or overlay.get("val") in {"0", "false"}
    except (
        OSError,
        BadZipFile,
        KeyError,
        ValueError,
        AttributeError,
        StopIteration,
        ET.ParseError,
    ):
        return {"expected": expected, "result": "unresolved"}
    kept = all(after[k] == before[k] for k in ("kind", "orientation", "series"))
    return {
        "expected": expected,
        "actual": after["legend"],
        "chart_and_data_preserved": kept,
        "non_overlapping": clear,
        "sha256": after["sha256"],
        "result": verdict(after["legend"] == expected, kept, clear),
    }


def outcomes(folder):
    source = chart(folder.parent / "dialogs/confirmed.pptx")
    if source["legend"] != "r" or not source["series"]:
        raise ValueError("unexpected starting slide")
    results = {k: saved(folder / (k + ".pptx"), source, v) for k, v in TARGETS.items()}
    return {
        "source": source,
        "initial": results,
        "totals": {
            state: sum(row["result"] == state for row in results.values())
            for state in ("completed", "failed", "unresolved")
        },
        "extra_request": saved(folder / "helped.pptx", source, "l"),
    }


def timing(turn):
    data = session_times(turn)
    data["declined_or_expired"] = turn.count(" declined_or_expired:")
    data["missing_images"] = turn.count(" WINDOW_JPEG 0 0")
    start = re.search(r"(?m)^(\d+) CLIP_MS (\d+)$", turn)
    audio = re.search(r"(?m)^(\d+) .+AUDIO$", turn)
    if not start or not audio or int(audio[1]) < int(start[1]) + 200 + int(start[2]):
        raise ValueError("invalid speech clock")
    # Charge time before an interruption to the same task, even when
    # the final reply addresses only the revised request.
    data["first_speech_end_to_reply_ms"] = (
        int(audio[1]) - int(start[1]) - 200 - int(start[2])
    )
    data["lost_view_after_input"] = turn.count(" window_changed_after_input:")
    data["delivery_receipts"] = len(
        re.findall(r"(?m)^\d+ STEP \w+ \d+ \S+ input_delivered", turn)
    )
    data["interrupted_click_ms"] = interaction("PROMPT voice " + turn, "click")[
        "interrupted_click_ms"
    ]
    return data


def session(folder, name):
    trace = speech_log(folder, name)
    if not trace.rstrip().endswith(" PASS"):
        raise ValueError("incomplete session")
    parts = trace.split("PROMPT voice ")[1:]
    rows = {}
    if name == "revise" and parts:
        rows["helped"] = timing(parts.pop())
    if len(parts) != (2 if name in {"final", "revise"} else 1):
        raise ValueError("unexpected number of instructions")
    rows[name] = timing("PROMPT voice ".join(parts))
    return rows


def score(folder):
    results = outcomes(folder)
    sessions = {}
    for name in TARGETS:
        try:
            sessions.update(session(folder, name))
        except (OSError, ValueError):
            # Partial diagnostics must never erase a verifiable artifact.
            sessions[name] = {"timing": "unresolved"}
            if name == "revise":
                sessions["helped"] = {"timing": "unresolved"}
    return {"outcomes": results, "sessions": sessions}


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
