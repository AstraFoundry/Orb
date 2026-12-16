"""Read native action receipts offline. This script never runs in the browser."""

import json
import re
import sys
from pathlib import Path

from score_guidance import normalize
from score_progress import speech_log


def audit(trace):
    if not trace.rstrip().endswith(" PASS"):
        raise ValueError("incomplete run")
    pending = None
    times = []
    for segment in trace.split("PROMPT voice ")[1:]:
        lines = segment.splitlines()
        prompt = lines[0]
        (clip,) = re.findall(r"^(\d+) CLIP_MS (\d+)$", segment, re.MULTILINE)
        start, length = map(int, clip)
        onset = start + 200
        end = onset + length
        ((heard, words),) = re.findall(r"^(\d+) HEARD (.+)$", segment, re.MULTILINE)
        if int(heard) < end:
            raise ValueError("final transcript before clip end")
        row = {
            "request": prompt,
            "transcript_match": normalize(prompt) == normalize(words),
            "asr_ms": int(heard) - end,
            "moves": [],
            "images": 0,
            "dropped": 0,
            "observations_after_prime": 0,
        }
        if pending:
            (flush,) = re.findall(r"^(\d+) FLUSH$", segment, re.MULTILINE)
            row["flush_ms"] = int(flush) - onset
            if not onset <= int(flush) <= int(heard):
                raise ValueError("invalid cancellation time")
        for line in lines[1:]:
            stamp, _, data = line.partition(" ")
            if not stamp.isdigit():
                continue
            at = int(stamp)
            if data.startswith("REVIEW "):
                match = re.fullmatch(r"REVIEW key (up|down|left|right)", data)
                if not match or pending or at < int(heard):
                    raise ValueError("unexpected approval")
                pending = match[1]
                row.setdefault("first_review_ms", at - end)
            elif data.startswith("STEP key "):
                if not pending and "screen_changed:" in data:
                    row["stale_before_review"] = row.get("stale_before_review", 0) + 1
                    continue
                if not pending:
                    raise ValueError("key without review")
                if " interrupted " in data and onset <= at <= int(heard):
                    row["interrupted_key"] = pending
                    row["cancel_ms"] = at - onset
                elif " input_delivered" in data and at >= int(heard):
                    row["moves"].append(pending)
                elif "screen_changed:" in data:
                    # A stale proposal is rejected before a review.
                    raise ValueError("stale step while a review was pending")
                else:
                    raise ValueError("unexpected receipt")
                pending = None
            elif data.startswith("STEP observe "):
                row["observations_after_prime"] += 1
            elif data.startswith("STEP stop "):
                if " stopped " not in data or pending:
                    raise ValueError("stop not confirmed")
                row["stop_ms"] = at - end
                row["stop_from_onset_ms"] = at - onset
            elif data.startswith("STEP ") and not data.startswith("STEP prime "):
                raise ValueError("unexpected tool activity")
            elif data.startswith("WINDOW_JPEG "):
                row["images" if int(data.split()[1]) else "dropped"] += 1
            elif data.endswith("AUDIO"):
                row["first_pcm_ms"] = at - end
                row["reply"] = data.removesuffix("AUDIO")
        if ("flush_ms" in row) != ("cancel_ms" in row):
            raise ValueError("pending review survived interruption")
        if normalize(prompt) == "stop" and (
            "stop_ms" not in row or row["moves"] or "first_review_ms" in row
        ):
            raise ValueError("unexpected input after stop")
        times.append(row)
    if pending or not times:
        raise ValueError("unfinished review or empty trace")
    return times


def report(folder):
    runs = {
        name: audit(speech_log(folder, name))
        for name in ("publicgame", "gamehalt", "gamerepeat")
    }
    from PIL import Image, ImageChops

    for before, after in (("game5", "gamestop"), ("game11", "gameend")):
        with (
            Image.open(folder / f"{before}.png") as a,
            Image.open(folder / f"{after}.png") as b,
        ):
            if (
                a.size != b.size
                or ImageChops.difference(a.convert("RGB"), b.convert("RGB")).getbbox()
            ):
                raise ValueError("board changed after stop")
    return runs


if __name__ == "__main__":
    print(json.dumps(report(Path(sys.argv[1])), indent=2))
