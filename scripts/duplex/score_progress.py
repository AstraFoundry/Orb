"""Compare repeated desktop inputs and grade the saved draft independently."""

import hashlib
import json
import re
import sys
from pathlib import Path

from compare_flows import cohort, outcome_audit
from report import group, stats
from score_deepseek import check_route, words
from score_playback import paired_results, summarize


def transitions(rows):
    inputs = []
    repeats = cycles = unchanged = 0
    for row in rows:
        seen, edges = set(), set()
        for a in row["actions"] or []:
            sent = a["status"].rstrip(":") in {
                "input_delivered",
                "edit_verified",
                "edit_not_verified",
                "delivery_unknown",
                "window_changed_after_input",
            }
            if ("input" in a) != sent or ("before" in a) != sent:
                raise ValueError("missing or unexpected input identity")
            if not sent:
                continue
            if any(type(a[k]) is not int or a[k] < 1 for k in ("input", "before")):
                raise ValueError("invalid input identity")
            if a["status"].rstrip(":") not in {"input_delivered", "edit_verified"}:
                continue
            if type(a.get("after")) is not int or a["after"] < 1:
                raise ValueError("missing readback identity")
            pair = (a["before"], a["input"])
            edge = (*pair, a["after"])
            repeats += pair in seen
            cycles += edge in edges
            seen.add(pair)
            edges.add(edge)
            unchanged += bool(a.get("unchanged"))
            inputs.append(a)
    return {
        "inputs_with_readback": len(inputs),
        "same_input_from_same_view": repeats,
        "same_input_and_transition": cycles,
        "no_visible_change": unchanged,
        "step_ms": stats(a["end"] - a["at"] for a in inputs),
        "click_ms": stats(a["end"] - a["at"] for a in inputs if a["op"] == "click"),
    }


def speech_log(folder, name):
    trace = (folder / (name + ".txt")).read_text()
    if "ASR deepseek-asr | TTS deepseek-tts | input deepseek-tts" not in trace:
        raise ValueError("unverified speech")
    if re.search(r" REVIEW (?:click|double_click) Send| ERROR ", trace):
        raise ValueError("unexpected send proposal or failure")
    return trace


def check_approval(folder):
    _, decline, takeover, save = speech_log(folder, "approval").split("PROMPT voice ")
    for turn, code in [
        (decline, "declined_or_expired"),
        (takeover, "user_takeover_or_screen_changed"),
    ]:
        if (
            " REVIEW click Open · Demo.mp4" not in turn
            or code not in turn
            or " input_delivered" in turn
            or " edit_verified" in turn
        ):
            raise ValueError("unverified decline or stale selection")
    if (
        save.count(" REVIEW ") != 1
        or " REVIEW click Save · Shader" not in save
        or " input_delivered but no visible change" not in save
        or " I cannot verify the result.AUDIO" not in save
        or " SIGNAL_MS " not in save
    ):
        raise ValueError("unverified save feedback")
    return {"declined": True, "stale_selection_blocked": True, "unconfirmed_save": True}


def check_mail(folder, name):
    trace = speech_log(folder, name)
    saved = json.loads((folder / (name + ".json")).read_text())
    clip = (folder.parent / "native" / "shader.mp4").read_bytes()
    (note,) = re.findall(r"^\d+ REVIEW type (.+)$", trace, re.MULTILINE)
    if (
        saved["attachments"]
        != [{"name": "Shader.mp4", "sha256": hashlib.sha256(clip).hexdigest()}]
        or saved["to"] != "Kate <kate@example.invalid>"
        or saved["subject"] != "Re: Shader version for next week"
        or saved["reply_to_id"] != "<graphics@example.invalid>"
        or not saved["body"].endswith(
            "Please send a screen recording next week. " + note
        )
        or saved["sent_bytes"] != 0
        or saved["outbox_bytes"] != 0
        or trace.count(" REVIEW click Save\n") != 1
    ):
        raise ValueError("unexpected saved draft or review")
    result = {"draft": True, "requests": trace.count("PROMPT voice ")}
    if name == "audit":
        _, wrong, corrected = trace.split("PROMPT voice ")
        if (
            not wrong.rstrip().endswith("REVIEW click Open")
            or not re.search(
                r"STEP click \d+  interrupted .*?REVIEW click Shader.mp4.*?REVIEW click Open.*?REVIEW click Save",
                corrected,
                re.DOTALL,
            )
            or "declined_or_expired" not in corrected
        ):
            raise ValueError("missing intervention")
        result["review_interrupted_ms"] = (
            int(re.search(r"(\d+) STEP click \d+  interrupted", corrected)[1])
            - int(re.search(r"(\d+) CLIP_MS", corrected)[1])
            - 200
        )
    if name == "choice" and (
        " REVIEW click Shader.mp4" not in trace or " REVIEW click Demo.mp4" in trace
    ):
        raise ValueError("wrong selection")
    if name == "repeat":
        _, first, check, redirect, query = trace.split("PROMPT voice ")
        if (
            " edit_verified " not in first
            or " REVIEW click Save\n" not in first
            or not check.rstrip().endswith("REVIEW key cmd + n")
            or " STEP key 0  interrupted " not in redirect
            or redirect.index(" interrupted ") > redirect.index(" REVIEW key cmd + tab")
            or " STEP click " not in redirect
            or " REVIEW " in query
            or "Shader.mp4" not in query.split(" HEARD ")[-1]
        ):
            raise ValueError("unverified edit, takeover or read-only query")
        result["review_interrupted_ms"] = (
            int(re.search(r"(\d+) STEP key 0  interrupted", redirect)[1])
            - int(re.search(r"(\d+) CLIP_MS", redirect)[1])
            - 200
        )
    if name in ("repeat", "choice"):
        first = trace.split("PROMPT voice ")[1]
        start, duration = map(int, re.search(r"(\d+) CLIP_MS (\d+)", first).groups())
        end = start + 200 + duration
        at, signal = map(int, re.search(r"(\d+) SIGNAL_MS (\d+)", first).groups())
        reviews = list(map(int, re.findall(r"^(\d+) REVIEW ", first, re.MULTILINE)))
        actions = list(
            map(
                int,
                re.findall(
                    r"^(\d+) STEP [^\n]*? (?:input_delivered|edit_verified)",
                    first,
                    re.MULTILINE,
                ),
            )
        )
        intervals = [b - a for a, b in zip(reviews, actions, strict=True)]
        if min(intervals) < 0 or not end <= reviews[0] < actions[-1] <= at:
            raise ValueError("bad review chronology")
        result |= {
            "first_request_reviews": len(reviews),
            "first_review_ms": reviews[0] - end,
            "last_input_receipt_ms": actions[-1] - end,
            "total_review_to_receipt_ms": sum(intervals),
            "final_signal_ms": at + signal - end,
        }
    return result


def workflow_results(rows, labels):
    check_route(rows.values())
    return (
        summarize(rows)
        | transitions(rows.values())
        | {
            "asr_ms": group(list(rows.values()))["asr_ms"],
            "matching_asr": sum(
                words(r.get("asr", "")) == "pleasecompletetheexerciseshownonthescreen"
                for r in rows.values()
            ),
            "inferences": sum(r["rounds"] for r in rows.values()),
            "edits_unverified": sum(
                a["status"].startswith("edit_not_verified")
                for r in rows.values()
                for a in r["actions"] or []
            ),
            "repeat_limit": sum(
                "avoid repeating that step" in r.get("reply", "") for r in rows.values()
            ),
            "step_limit": sum(
                "reached the step limit" in r.get("reply", "") for r in rows.values()
            ),
            "outcomes": outcome_audit(rows, labels),
        }
    )


def score(folder):
    out = {}
    reference = None
    for name in (
        "loops0",
        "loops1",
        "loops2",
        "loops3",
        "loops4",
        "loops5",
        "validation",
    ):
        rows = cohort(folder / name)
        labels = json.loads((folder / f"{name}-outcomes.json").read_text())
        out[name] = workflow_results(rows, labels)
        if reference is None:
            reference = rows
        else:
            out[name]["vs_initial"] = paired_results(reference, rows)
    out["mail"] = {
        n: check_mail(folder, n) for n in ("recovery", "repeat", "choice", "audit")
    }
    out["approval"] = check_approval(folder)
    return out


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2, ensure_ascii=False))
