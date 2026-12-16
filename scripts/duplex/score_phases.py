"""Inspect stored artifacts, then attribute elapsed time in native trials."""

import json
import re
import sys
from pathlib import Path

from grade_chart import chart
from grade_recipe import saved_amounts
from score_choices import saved
from score_corrections import verdict
from score_dialogs import slide
from score_progress import speech_log


def recipe(path, *, extra=None):
    expected = {"flour": 125, "sugar": 80, "butter": 110, "cocoa": 45}
    if extra:
        expected.update(extra)
    return verdict(saved_amounts(path, expected))


def artifacts(folder):
    before = chart(folder.parent / "dialogs/confirmed.pptx")
    results = {
        name: saved(folder / (name + ".pptx"), before, "t")["result"]
        for name in ("baseline", "revised", "aligned")
    }
    results["redirect"] = slide(folder, "redirect.pptx")["result"]
    for name in ("recipe", "retake"):
        results[name] = recipe(folder / (name + "-saved.txt"))
    return results


def steps(trace):
    # Match the entire sequence. A missing input receipt cannot be
    # interpreted as a stopped action or a zero-duration operation.
    marks = []
    pattern = (
        r"(?m)^(\d+) (STEP_BEGIN|REVIEW|REVIEW_END|INPUT_BEGIN|INPUT_END|STEP) (.+)$"
    )
    for stamp, event, detail in re.findall(pattern, trace):
        if event == "STEP_BEGIN" and marks:
            raise ValueError("unfinished step")
        if marks and int(stamp) < marks[-1][0]:
            raise ValueError("clock moved backwards")
        marks.append((int(stamp), event, detail))
        if event != "STEP":
            continue
        seq = [m[1] for m in marks]
        if seq not in (
            ["STEP_BEGIN", "STEP"],
            ["STEP_BEGIN", "REVIEW", "REVIEW_END", "STEP"],
            ["STEP_BEGIN", "REVIEW", "REVIEW_END", "INPUT_BEGIN", "INPUT_END", "STEP"],
        ):
            raise ValueError("incomplete input timing")
        op = marks[0][2]
        if any(
            text.split()[0] != op for _, kind, text in marks if kind != "REVIEW_END"
        ):
            raise ValueError("mismatched operation")
        if len(seq) > 2 and marks[2][2] not in {"true", "false", "cancelled"}:
            raise ValueError("unknown decision")
        if "INPUT_BEGIN" in seq and marks[2][2] != "true":
            raise ValueError("dispatch without acceptance")
        yield (
            {kind: at for at, kind, _ in marks},
            op,
            marks[2][2] if len(seq) > 2 else None,
            detail,
        )
        marks = []
    if marks:
        raise ValueError("incomplete trace")


def timing(trace):
    if not trace.rstrip().endswith(" PASS"):
        raise ValueError("incomplete trial")
    return turn_timing(trace)


def turn_timing(trace):
    clips = [
        (int(at) + 200, int(at) + 200 + int(length))
        for at, length in re.findall(r"(?m)^(\d+) CLIP_MS (\d+)$", trace)
    ]
    (audio,) = map(int, re.findall(r"(?m)^(\d+) .+AUDIO$", trace))
    (lead,) = map(int, re.findall(r"(?m)^\d+ SIGNAL_MS (\d+)$", trace))
    actions = list(steps(trace))
    if not clips or not actions or audio < clips[-1][1]:
        raise ValueError("missing timing evidence")
    cost = {
        "preflight": 0,
        "operator": 0,
        "pending_until_cancel": 0,
        "revalidate": 0,
        "input": 0,
        "readback": 0,
    }
    cancelled = []
    reviewed = []
    clicks = []
    for stamps, op, decision, detail in actions:
        if decision is None:
            continue
        reviewed.append(stamps["REVIEW"])
        cost["preflight"] += stamps["REVIEW"] - stamps["STEP_BEGIN"]
        delay = stamps["REVIEW_END"] - stamps["REVIEW"]
        if decision == "cancelled":
            starts = [at for at, _ in clips if stamps["REVIEW"] <= at <= stamps["STEP"]]
            if len(starts) != 1 or " interrupted " not in detail:
                raise ValueError("unpaired interruption")
            cost["pending_until_cancel"] += delay
            cancelled.append({"op": op, "ms": stamps["STEP"] - starts[0]})
        else:
            cost["operator"] += delay
        if "INPUT_BEGIN" in stamps:
            cost["revalidate"] += stamps["INPUT_BEGIN"] - stamps["REVIEW_END"]
            duration = stamps["INPUT_END"] - stamps["INPUT_BEGIN"]
            cost["input"] += duration
            cost["readback"] += stamps["STEP"] - stamps["INPUT_END"]
            if op == "click":
                clicks.append(duration)
    total = audio - clips[0][1]
    return {
        "reviews": len(reviewed),
        "first_review_ms": reviewed[0] - clips[0][1] if reviewed else None,
        "cancelled_before_input": cancelled,
        "first_end_to_pcm_ms": total,
        "outside_review_ms": total - cost["operator"] - cost["pending_until_cancel"],
        "latest_end_to_pcm_ms": audio - clips[-1][1],
        "last_step_to_pcm_ms": audio - actions[-1][0]["STEP"],
        "first_end_to_signal_ms": total + lead,
        "reviewed_steps_ms": cost,
        "single_click_ms": clicks,
        "missing_images": len(re.findall(r"(?m)^\d+ WINDOW_JPEG 0 \d+$", trace)),
    }


def score(folder):
    results = artifacts(folder)
    diagnostics = {}
    for name in results:
        try:
            diagnostics[name] = timing(speech_log(folder, name))
        except (OSError, ValueError):
            diagnostics[name] = {"timing": "unresolved"}
    unchanged = {}
    for name in ("recipe", "retake"):
        try:
            original = (folder.parent / "corrections/state/initial.txt").read_bytes()
            unchanged[name] = all(
                (folder / f"{name}-{stage}.txt").read_bytes() == original
                for stage in ("pending", "interrupted")
            )
        except OSError:
            unchanged[name] = None
    return {
        "outcomes": results,
        "unchanged_during_interruption": unchanged,
        "timing": diagnostics,
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
