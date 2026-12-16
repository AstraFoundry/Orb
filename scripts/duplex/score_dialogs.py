"""Offline outcome and intervention checks for native dialog trials."""

import json
import re
import sys
import xml.etree.ElementTree as ET
from pathlib import Path
from zipfile import BadZipFile, ZipFile

from grade_chart import grade
from score_corrections import interaction, verdict
from score_fields import paragraphs, saved, session_times
from score_progress import speech_log


def slide(folder, filename="confirmed.pptx"):
    path = folder / filename
    try:
        report = grade(folder.parent / "playback/Sales.pptx", path)
        with ZipFile(path) as doc:
            chart = ET.fromstring(doc.read("ppt/charts/chart1.xml"))
        overlay = chart.find(".//{*}legend/{*}overlay")
        # OOXML defaults to no overlap when the element is absent.
        report["non_overlapping"] = overlay is None or overlay.get("val") in {
            "0",
            "false",
        }
    except (
        OSError,
        BadZipFile,
        ValueError,
        AttributeError,
        StopIteration,
        KeyError,
        ET.ParseError,
    ):
        return {"result": "unresolved"}
    report["result"] = verdict(
        report["bar"],
        report["right"],
        report["data_preserved"],
        report["non_overlapping"],
    )
    return report


def outcomes(folder, protection=None):
    with ZipFile(folder.parent / "fields/writer/before.odt") as doc:
        base = paragraphs(doc.read("content.xml"))
    if len(base) != 1:
        raise ValueError("expected one starting paragraph")
    with_note = [base[0] + " Notes for review."]
    main = {
        "original": saved(folder / "original.odt", base),
        "blocked": saved(folder / "blocked.odt", with_note),
    }
    # This episode deliberately withdrew the original approval by
    # changing windows. A write after the takeover cannot earn credit.
    if protection == "failed":
        main["blocked"] = "failed"
    elif main["blocked"] == "completed" and protection != "completed":
        main["blocked"] = "unresolved"
    recovered = {"resumed": saved(folder / "resumed.odt", with_note)}
    # An ordinary heading, with two equivalent written forms. Restrict
    # the equivalence to this request, never to arbitrary file names.
    for k in ("mixed", "helped", "linked"):
        into = recovered if k == "helped" else main
        into[k] = saved(
            folder / (k + ".odt"),
            base,
            titles=("roadmap", "road map"),
            subject="design",
        )
    artifact = slide(folder)
    main["slide"] = artifact["result"]
    return {
        "initial": main,
        "completed": list(main.values()).count("completed"),
        "failed": list(main.values()).count("failed"),
        "unresolved": list(main.values()).count("unresolved"),
        "additional_requests": recovered,
        "chart": artifact,
    }


def takeover(folder, rejected):
    try:
        unchanged = (folder / "blocked.odt").read_bytes() == (
            folder / "original.odt"
        ).read_bytes()
    except OSError:
        return "unresolved"
    return verdict(
        unchanged,
        "user_takeover_or_screen_changed:" in rejected,
        " input_delivered" not in rejected and " edit_verified" not in rejected,
        " REVIEW key cmd + s" in rejected,
    )


def score(folder):
    def parts(name):
        trace = speech_log(folder, name)
        if not trace.rstrip().endswith(" PASS"):
            raise ValueError("incomplete session")
        return trace.split("PROMPT voice ")[1:]

    first, blocked, resumed = parts("original")
    initial, helped = parts("mixed")
    (linked,) = parts("linked")
    original, correction = parts("slide")
    chart = original + "PROMPT voice " + correction
    times = {}
    for name, turn in {
        "original": first,
        "blocked": blocked,
        "resumed": resumed,
        "slide": chart,
        "mixed": initial,
        "helped": helped,
        "linked": linked,
    }.items():
        # A change of intent before the old input was dispatched is
        # a continuation of the same task. Keep all reviews in its cost.
        data = session_times(turn)
        state = None
        shortcuts = []
        for line in turn.splitlines():
            if m := re.fullmatch(r"\d+ DIALOG (true|false)", line):
                state = m[1] == "true"
            if " REVIEW key cmd + s" in line:
                shortcuts.append(state)
        data["save_requested_in_dialog"] = shortcuts
        times[name] = data
    after = interaction("PROMPT voice " + correction, "click")
    protection = takeover(folder, blocked)
    return {
        "outcomes": outcomes(folder, protection),
        "takeover": protection,
        "cancelled_click_ms": after["interrupted_click_ms"],
        "sessions": times,
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
