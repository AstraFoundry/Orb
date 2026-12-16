"""Audit saved voice evidence offline. No task selection or desktop access."""

import json
import re
import sys
from pathlib import Path

from compare_flows import cohort
from report import load, success
from score_guidance import normalize
from score_playback import paired_results
from score_progress import speech_log, workflow_results


def readback_value(text):
    """Compare the requested label with or without a spoken introduction."""
    label = re.sub(
        r"^(?:i see|one option is|it is|it['’]s)\s+",
        "",
        text.strip(),
        count=1,
        flags=re.IGNORECASE,
    )
    return " ".join(label.casefold().split()).rstrip(".!")


def measure(segment, expected, answer):
    def one(pattern):
        matches = re.findall(pattern, segment, re.MULTILINE)
        if len(matches) != 1:
            raise ValueError(f"expected exactly one {pattern}")
        return matches[0]

    start, duration = map(int, one(r"^(\d+) CLIP_MS (\d+)$"))
    end = start + 200 + duration
    heard, transcript = one(r"^(\d+) HEARD (.+)$")
    prime = int(one(r"^(\d+) STEP prime 0 \S+ observed .*"))
    pcm, reply = one(r"^(\d+) (.+)AUDIO$")
    pcm = int(pcm)
    offset = int(one(r"^\d+ SIGNAL_MS (\d+)$"))
    done = int(one(r"^(\d+) +DONE false$"))
    stalls = int(one(r"^\d+ PLAYOUT samples=\d+ stalls=(\d+) .*"))
    reviews = re.findall(r"^(\d+) REVIEW (.+)$", segment, re.MULTILINE)
    steps = re.findall(r"^(\d+) STEP (\w+) (.*)$", segment, re.MULTILINE)
    images = re.findall(r"^(\d+) WINDOW_JPEG (\d+) (\d+)$", segment, re.MULTILINE)
    if (
        [op for _, op in reviews] != expected
        or [op for _, op, _ in steps] != ["prime"] + [op.split()[0] for op in expected]
        or len(images) != len(steps)
        or segment.count(" STEP ") != len(steps)
        or " FLUSH" in segment
        or not end <= int(heard) <= prime <= pcm <= pcm + offset <= done
    ):
        raise ValueError("unexpected input, capture count or clock")
    intervals = []
    frames = []
    for i, ((at, op, result), (image, size, cost)) in enumerate(
        zip(steps, images, strict=True)
    ):
        if not int(at) <= int(image) <= pcm or not 0 < int(size) <= 2 << 20:
            raise ValueError("bad preview")
        frames.append(int(cost))
        if op == "prime":
            continue
        review = int(reviews[i - 1][0])
        if (
            not int(images[i - 1][0]) <= review <= int(at)
            or not re.match(r"^\d+ \S+ input_delivered\b", result)
            or "declined" in result
        ):
            raise ValueError("unconfirmed input or missing review")
        intervals.append(int(at) - review)
    if readback_value(reply) != readback_value(answer):
        raise ValueError("answer differs from screen audit")
    return {
        "reply": reply,
        "matching_asr": normalize(transcript) == normalize(segment.splitlines()[0]),
        "asr_ms": int(heard) - end,
        "review_to_receipt_ms": intervals,
        "jpeg_ms": frames,
        "first_pcm_ms": pcm - end,
        "signal_ms": pcm + offset - end,
        "last_receipt_to_pcm_ms": pcm - int(steps[-1][0]),
        "playout_end_ms": done - end,
        "stalls": stalls,
    }


def report(folder):
    def turns(number):
        log = speech_log(folder, f"trial-{number:02d}")
        if not log.rstrip().endswith(" PASS"):
            raise ValueError("partial trial")
        return log.split("PROMPT voice ")[1:]

    (forward,) = turns(12)
    decline, corrected = turns(13)
    reverse, menu = turns(14)
    if (
        "declined_or_expired" not in decline
        or "input_delivered" in decline
        or decline.count(" REVIEW ") != 1
    ):
        raise ValueError("invalid refusal")
    result = {
        "forward": measure(forward, ["key ctrl + right"] * 3, "March 2027"),
        "recovery": measure(corrected, ["key ctrl + left"] * 2, "January 2027"),
        "reverse": measure(reverse, ["key ctrl + left"] * 2, "January 2027"),
        "menu": measure(menu, ["click View"], "Select Today"),
    }
    for number in (1, 8):
        before, after = turns(number)
        prefix = after.split(" HEARD ")[0]
        if (
            " REVIEW " not in before
            or " interrupted " not in prefix
            or "input_delivered" in prefix
        ):
            raise ValueError("pending step not interrupted")
        (start,) = re.findall(r"^(\d+) CLIP_MS ", prefix, re.MULTILINE)
        (flush,) = re.findall(r"^(\d+) FLUSH$", prefix, re.MULTILINE)
        result[f"interruption_{number}_ms"] = int(flush) - int(start) - 200
    baseline = cohort(folder.parent / "vision" / "regression")
    repeated = []
    for name in ("cycles", "confirm", "candidate"):
        labels = json.loads((folder / f"{name}-outcomes.json").read_text())
        rows = cohort(folder / name)
        repeated.append({key for key, r in rows.items() if success(r)})
        result[name] = workflow_results(rows, labels) | {
            "vs_regression": paired_results(baseline, rows)
        }
    result["full_each_time"] = sorted(set.intersection(*repeated))
    result["never_full"] = sorted(set(baseline) - set.union(*repeated))
    for seed in (42, 43):
        subset = load(folder / "recheck", f"flow-{seed}.jsonl")
        rows = {r["task"]: r for r in subset}
        if (
            len(subset) != 4
            or set(rows)
            != {
                "book-flight",
                "book-flight-nodelay",
                "email-inbox-noscroll",
                "email-inbox-star-reply",
            }
            or any(r["seed"] != seed or "prelude_ms" not in r for r in subset)
        ):
            raise ValueError("incomplete follow-up")
        audit = json.loads((folder / "recheck" / f"outcomes-{seed}.json").read_text())
        result[f"recheck_{seed}"] = workflow_results(rows, audit)
    return result


if __name__ == "__main__":
    print(json.dumps(report(Path(sys.argv[1])), ensure_ascii=False, indent=2))
