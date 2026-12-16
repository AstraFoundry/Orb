"""Replay the evidence checks for individually reviewed line changes."""

import hashlib
import json
import re
import sys
from pathlib import Path

from score_phases import turn_timing
from score_restore import editor
from score_shader import distances, motion, samples


def assess(before, disk, value, review):
    # The operator assessed meaning in the actual editor. Digests bind that
    # assessment to those artifacts. A different draft needs fresh review.
    if (
        value is None
        or hashlib.sha256(before).hexdigest() != review["source_sha256"]
        or hashlib.sha256(value.encode()).hexdigest()
        != review["reviewed_buffer_sha256"]
    ):
        return "review required"
    if review.get("intent_met") is False:
        return "fail"
    if review.get("intent_met") is not True:
        return "review required"
    if review["mode"] == "save":
        expected = (value.removesuffix("\n") + "\n").encode()
    elif review["mode"] in {"draft", "stop"}:
        expected = before
    else:
        raise ValueError("unknown persistence instruction")
    return "pass" if disk == expected else "fail"


def summarize(trace):
    t = turn_timing(trace)
    return {
        "reviews": t["reviews"],
        "first_review_ms": t["first_review_ms"],
        "reply_pcm_ms": t["latest_end_to_pcm_ms"],
        "outside_review_ms": t["outside_review_ms"],
        "cancelled": t["cancelled_before_input"],
        "playout_finished": " DONE false" in trace and " PLAYOUT " in trace,
        "edit_readbacks": len(
            re.findall(r"(?m)^\d+ STEP replace .* edit_verified ", trace)
        ),
        "inferences_offering_plans": trace.count(" PLANNER multiline"),
        "proposal_issues": re.findall(r"(?m)^\d+ PROPOSAL_ISSUE \w+ (\w+)", trace),
    }


def score(folder):
    reviews = json.loads((folder / "reviews.json").read_text())
    base = (folder / "base.disk").read_bytes()
    documents = {}
    shader = {}
    for name in [*reviews, "feedback", "group", "grid", "retry"]:
        trace = (folder / f"{name}.txt").read_text()
        if not trace.rstrip().endswith(" PASS"):
            raise ValueError("unfinished run")
        view = editor(folder, name)
        value = view[2] if view else None
        disk = (folder / f"{name}.disk").read_bytes()
        if name in reviews:
            review = reviews[name]
            before = (folder / review["source"]).read_bytes()
            result = assess(before, disk, value, review)
            item = summarize(trace)
            if review["mode"] == "stop":
                cancel = trace.partition(" REVIEW_END cancelled")
                if (
                    not item["cancelled"]
                    or " INPUT_BEGIN " in cancel[-1]
                    or " stopped " not in cancel[-1]
                ):
                    result = "fail"
            documents[name] = {"result": result, **item}
            continue
        turns = re.split(r"(?m)(?=^\d+ PROMPT voice )", trace)[1:]
        shader[name] = {
            "result": "fail" if disk == base else "render review required",
            "disk_changed": disk != base,
            "buffer_changed": None
            if value is None
            else value != base.decode().removesuffix("\n"),
            **summarize(turns[0]),
        }
        if name == "feedback":
            first, second = (samples(folder / f"saved{i}.png") for i in (1, 2))
            shader["follow_up_save"] = {
                "matches_previous_buffer": value is not None
                and (value + "\n").encode() == (folder / "saved.disk").read_bytes(),
                "motion": motion(first, second),
                "quadrant_pairs": [distances(first), distances(second)],
                **summarize(turns[1]),
            }
    return {"documents": documents, "shader": shader}


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
