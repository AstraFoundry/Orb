"""Audit voice routing and score public logs without another API call."""

import json
import re
import sys
from pathlib import Path

from compare_flows import cohort, outcome_audit
from grade_chart import grade
from report import group, stats
from score_playback import overlap, paired_results, summarize


def words(text):
    return re.sub(r"[\W_]", "", text).casefold()


def check_route(rows, *, require_input=True):
    for row in rows:
        if (row.get("recognizer"), row.get("speaker")) != (
            "deepseek-asr",
            "deepseek-tts",
        ):
            raise ValueError("unexpected speech route")
        if require_input and row.get("input_voice") != "deepseek-tts":
            raise ValueError("unexpected microphone fixture")


def score(folder):
    runs = [cohort(folder / name) for name in ("run1", "run2")]
    reference = cohort(folder.parent / "playback" / "final")
    result = {}
    for name, rows in zip(("first", "repeat"), runs, strict=True):
        check_route(rows.values())
        result[name] = summarize(rows) | {
            "asr_ms": group(list(rows.values()))["asr_ms"],
            "instruction_matches": sum(
                words(row["asr"]) == "pleasecompletetheexerciseshownonthescreen"
                for row in rows.values()
            ),
        }
    result["paired_change_from_local"] = paired_results(reference, runs[1])
    result["outcomes"] = outcome_audit(
        runs[1], json.loads((folder / "outcomes.json").read_text())
    )
    readback = [
        json.loads(line)
        for line in (folder / "readback.jsonl").read_text().splitlines()
    ]
    check_route(readback, require_input=False)
    if len(readback) != 12 or len({(r["text"], r["voice"]) for r in readback}) != 12:
        raise ValueError("incomplete voice readback")
    result["readback"] = {
        "mismatches": [
            [r["voice"], r["text"], r["heard"]]
            for r in readback
            if words(r["text"]) != words(r["heard"])
        ],
        **{
            key: stats(r[key] for r in readback)
            for key in ("first_pcm_ms", "tts_ms", "asr_ms")
        },
    }

    def trace(name):
        text = (folder / (name + "-trace.txt")).read_text()
        if "ASR deepseek-asr | TTS deepseek-tts | input deepseek-tts" not in text:
            raise ValueError("unverified native route")
        return text

    result["overlap"] = [overlap(trace(n)) for n in ("ds2", "ds3")]
    for n in ("dscorrect", "dscorrectzh"):
        t = trace(n)
        inputs = [
            op
            for op in re.findall(r"^\d+ STEP (\w+)", t, re.MULTILINE)
            if op not in {"prime", "observe"}
        ]
        if (
            " REVIEW " in t
            or inputs != ["circle"]
            or "target New Tab" not in t
            or " DONE false" not in t
        ):
            raise ValueError("unexpected dispatch or incomplete trial")
        request = t.partition("PROMPT voice ")[2].splitlines()[0]
        transcript = t.partition(" HEARD ")[2].splitlines()[0]
        result[n] = {"match": words(request) == words(transcript), "actions": inputs}
    slide = trace("chartds")
    if (
        slide.count("PROMPT voice ") != 2
        or "interrupted reset" not in slide
        or " REVIEW click Bottom" in slide
    ):
        raise ValueError("unexpected slide sequence")
    original = folder.parent / "playback" / "Sales.pptx"
    saved = grade(original, folder / "VoiceCloud.pptx")
    if saved != json.loads((folder / "chart.json").read_text()):
        raise ValueError("slide artifact changed")
    result["slide"] = {k: saved[k] for k in ("right", "bar", "data_preserved")}
    return result


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2, ensure_ascii=False))
