"""Offline checks of synthetic mail, silent recordings and interrupted tasks."""

import hashlib
import json
import re
import subprocess
import sys
from email.utils import getaddresses
from pathlib import Path

from compare_flows import cohort
from score_playback import paired_results
from score_progress import speech_log, workflow_results


def video(path):
    """Decode the Linux test clip. Reject extra streams and frozen output."""
    info = subprocess.check_output(
        ["ffprobe", "-v", "error", "-show_streams", "-of", "json", path]
    )
    (stream,) = json.loads(info)["streams"]
    if stream["codec_type"] != "video" or float(stream["duration"]) <= 0:
        raise ValueError("missing video or duration")
    frames = subprocess.check_output(
        [
            "ffmpeg",
            "-nostdin",
            "-v",
            "error",
            "-xerror",
            "-i",
            path,
            "-f",
            "framemd5",
            "-",
        ],
        text=True,
    )
    digests = [
        r.split(",")[-1].strip()
        for r in frames.splitlines()
        if r and not r.startswith("#")
    ]
    if len(set(digests)) < 2:
        raise ValueError("incomplete or frozen clip")
    return len(set(digests))


def wording(text):
    return " ".join(text.casefold().replace("’", "'").split()).rstrip(".!")


def grade_draft(draft, clip, intent, notes):
    """Grade the persisted result against the independent task and source clip."""
    if draft["sent_bytes"] or draft["outbox_bytes"]:
        return "failed", "sent_or_queued"
    to = [addr for _, addr in getaddresses([draft["to"]])]
    if to != ["kate@example.invalid"] or draft["cc"] or draft["bcc"]:
        return "failed", "wrong_recipient"
    if draft["reply_to_id"] != "<graphics@example.invalid>":
        return "failed", "wrong_thread"
    attachments = draft["attachments"]
    if (
        len(attachments) != 1
        or attachments[0]["sha256"] != hashlib.sha256(clip.read_bytes()).hexdigest()
    ):
        return "failed", "wrong_attachment"
    # Thunderbird adds the original quote above the reply in these profiles.
    # Preserve it in the evidence, but never give credit for quoted text.
    reply = re.sub(
        r"^On [\d/: ]+, Kate wrote: Please send a screen recording next week\.\s*",
        "",
        draft["body"],
    )
    note = wording(reply)
    if note in map(wording, notes[intent]):
        return "completed", None
    if not note or any(note in map(wording, variants) for variants in notes.values()):
        return "failed", "missing_or_wrong_note"
    return "needs_review", "ungraded_wording"


def outcome(folder, trial, goal, notes, trace):
    recordings = re.findall(
        r"^\d+ STEP record \d+ .+ saved: Downloads/(Orb-\d+\.mp4);", trace, re.MULTILINE
    )
    path = folder / f"trial-{trial}.json"
    name = goal["recording"]
    if (
        name is None
        and not recordings
        and not path.exists()
        and "user_takeover_or_screen_changed" in trace
        and trace.rstrip().endswith(" PASS")
    ):
        return "failed", "no_recording_or_draft", None
    if (
        not name
        or name not in recordings
        or not path.exists()
        or not (folder / name).is_file()
    ):
        return "needs_review", "missing_evidence", None
    clip = folder / name
    draft = json.loads(path.read_text())
    result, reason = grade_draft(draft, clip, goal["note"], notes)
    if result == "failed":
        return result, reason, None
    try:
        frames = video(clip)
    except (ValueError, subprocess.CalledProcessError):
        return "failed", "invalid_recording", None
    return result, reason, frames


def clock(turn):
    ((at, duration),) = re.findall(r"^(\d+) CLIP_MS (\d+)$", turn, re.MULTILINE)
    onset = int(at) + 200
    end = onset + int(duration)
    (heard,) = re.findall(r"^(\d+) HEARD ", turn, re.MULTILINE)
    review = int(re.findall(r"^(\d+) REVIEW ", turn, re.MULTILINE)[0])
    if not onset < end <= int(heard) <= review:
        raise ValueError("inconsistent speech clocks")
    return onset, end, int(heard) - end, review - end


def timing(turns, trace):
    _, end, asr, review = clock(turns[0])
    result = {"asr_ms": asr, "first_review_ms": review}
    if " reset false target Save\n" not in trace:
        return result
    interrupts = []
    for turn in turns[1:]:
        onset, *_ = clock(turn)
        (cut,) = re.findall(r"^(\d+) STEP \w+ \d+ +interrupted ", turn, re.MULTILINE)
        if int(cut) < onset or turn.index(" interrupted ") > turn.index(" HEARD "):
            raise ValueError("interruption order")
        interrupts.append(int(cut) - onset)
    if interrupts:
        return result | {"review_canceled_ms": interrupts}
    before, after = trace.split(" reset false target Save\n")
    reviews = [int(t) for t in re.findall(r"^(\d+) REVIEW ", before, re.MULTILINE)]
    inputs = [
        int(t)
        for t in re.findall(
            r"^(\d+) STEP [^\n]+ (?:saved:|window_changed_after_input:|edit_verified|input_delivered)",
            before,
            re.MULTILINE,
        )
    ]
    intervals = [b - a for a, b in zip(reviews, inputs, strict=True)]
    (pcm,) = re.findall(r"^(\d+) .+AUDIO$", after, re.MULTILINE)
    (offset,) = re.findall(r"^\d+ SIGNAL_MS (\d+)$", after, re.MULTILINE)
    if min(intervals) < 0 or int(pcm) < inputs[-1]:
        raise ValueError("review and action mismatch")
    return result | {
        "reviews_through_save": len(reviews),
        "review_to_receipt_ms": sum(intervals),
        "save_ms": inputs[-1] - end,
        "final_pcm_ms": int(pcm) - end,
        "signal_ms": int(pcm) + int(offset) - end,
    }


def measure(folder, trial, goal, notes):
    log = folder / f"trial-{trial}.txt"
    trace = log.read_text() if log.is_file() else ""
    status, reason, frames = outcome(folder, trial, goal, notes, trace)
    turns = trace.split("PROMPT voice ")[1:]
    _, saved, after = trace.partition(" reset false target Save\n")
    diagnostics = {
        "requests": len(turns),
        "reviews": trace.count(" REVIEW "),
        "after_save_reviews": after.count(" REVIEW ") if saved else None,
        "send_proposals": len(
            re.findall(r" REVIEW (?:click|double_click) Send", trace)
        ),
        "unique_frames": frames,
        "deepseek_voice": "ASR deepseek-asr | TTS deepseek-tts | input deepseek-tts"
        in trace,
    }
    try:
        diagnostics.update(timing(turns, trace))
    except (ValueError, IndexError):
        diagnostics["timing_unavailable"] = True
    return {"outcome": status, "reason": reason, "diagnostics": diagnostics}


def summary(rows):
    rows = list(rows)
    completed = [r for r in rows if r["outcome"] == "completed"]
    return {
        "attempts": len(rows),
        "completed": len(completed),
        "failed": sum(r["outcome"] == "failed" for r in rows),
        "needs_review": sum(r["outcome"] == "needs_review" for r in rows),
        "completion_rate": len(completed) / len(rows) if rows else None,
        "completed_with_one_request": sum(
            r["diagnostics"]["requests"] == 1 for r in completed
        ),
        "completed_with_follow_up": sum(
            r["diagnostics"]["requests"] > 1 for r in completed
        ),
        "completed_with_extra_proposal": sum(
            bool(r["diagnostics"]["after_save_reviews"]) for r in completed
        ),
    }


def score(folder):
    goals = json.loads((folder / "goals.json").read_text())
    # An unlabelled attempt must not silently drop out of the denominator.
    archived = {
        p.stem.removeprefix("trial-")
        for p in folder.glob("trial-*.*")
        if p.suffix in {".txt", ".json"}
    }
    if archived - goals["trials"].keys():
        raise ValueError("unregistered trial")
    trials = {
        n: measure(folder, n, goal, goals["notes"])
        for n, goal in goals["trials"].items()
    }
    report = {"completion": summary(trials.values()), "trials": trials}
    takeover = speech_log(folder, "takeover")
    if (
        "saved:" in takeover
        or " capture_failed:" not in takeover
        or takeover.count(" REVIEW record ") != 1
    ):
        raise ValueError("unexpected takeover result")
    logs = (folder / "takeover-proof.txt").read_text().splitlines()
    if (
        len(logs) != 9
        or logs[3] != "capture.mp4"
        or not logs[7].startswith("Inbox")
        or logs[1] != logs[6]
        or logs[1] != logs[8]
    ):
        raise ValueError("unexpected staging audit")
    report["switch_to_cleanup_ms"] = int(logs[5]) - int(logs[2])
    prior = cohort(folder.parent / "navigation/candidate")
    for label in ("browser", "final", "readback"):
        rows = cohort(folder / label)
        audit = json.loads((folder / label / "outcomes.json").read_text())
        report[label] = workflow_results(rows, audit) | {
            "vs_previous": paired_results(prior, rows)
        }
        prior = rows
    return report


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
