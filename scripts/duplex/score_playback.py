"""Offline scoring for the final spoken answer, separately from progress."""

import itertools
import json
import re
import sys
from pathlib import Path

from compare_flows import cohort, compare, outcome_audit
from report import group, stats, success


def compact(text):
    return "".join(text.split())


def final_audio(row):
    """Locate the synthesis of the last caption, even across two sentences."""
    captions = row.get("captions") or []
    parts = row.get("synthesis") or []
    if "response_done" not in row or not captions or not parts:
        return None
    last = captions[-1]
    actions = row.get("actions") or []
    if last.get("progress") or (actions and last["at"] < actions[-1]["end"]):
        return None
    expected = compact(last["text"])
    if not expected:
        return None
    # A whole-text call is common with Kokoro. The new build may send
    # sentences separately. Require exact punctuation and an ordered,
    # contiguous suffix. Do not count a prefix or provisional response.
    emitted = ""
    for part in reversed(parts):
        emitted = compact(part["text"]) + emitted
        if emitted == expected:
            if actions and part["at"] < actions[-1]["end"]:
                return None
            return part["pcm"]
        if not expected.endswith(emitted):
            break
    return None


def validate(row):
    spoken = row.get("synthesis") or []
    if any(p["at"] > p["pcm"] for p in spoken):
        raise ValueError("invalid synthesis clock")
    if any(a["pcm"] > b["at"] for a, b in itertools.pairwise(spoken)):
        raise ValueError("out-of-order PCM")
    if "response_done" in row:
        # Individual clause lengths are floored to milliseconds. Runtime
        # counts the total sample length before conversion.
        difference = row["audio_ms"] - sum(p["audio_ms"] for p in spoken)
        if not 0 <= difference < max(1, len(spoken)):
            raise ValueError("synthesized and delivered lengths disagree")
        if spoken and spoken[-1]["pcm"] > row["response_done"]:
            raise ValueError("audio after completion")


def summarize(rows):
    for row in rows.values():
        validate(row)
    timing = group(list(rows.values()))
    receipts = {name: final_audio(row) for name, row in rows.items()}
    return {
        "full": timing["full"],
        "within_default": timing["full_within_default"],
        "errors": timing["errors"],
        "audio_missing": timing["pcm_missing"],
        "stale": timing["stale_audio"],
        "first_pcm_ms": timing["first_pcm_ms"],
        "first_input_ms": timing["first_input_ms"],
        "credit_ms": timing["full_credit_ms"],
        "response_done_ms": timing["response_done_ms"],
        "flush_ms": timing["flush_ms"],
        "final_missing": sorted(k for k, t in receipts.items() if t is None),
        "full_with_final": sum(
            t is not None and success(rows[k]) for k, t in receipts.items()
        ),
        "final_pcm_ms": stats(
            t - rows[k]["speech_end"] for k, t in receipts.items() if t is not None
        ),
        "final_after_action_ms": stats(
            t - rows[k]["actions"][-1]["end"]
            for k, t in receipts.items()
            if t is not None and rows[k].get("actions")
        ),
        "audio_ms": stats(row["audio_ms"] for row in rows.values()),
        "review_requests": sum(row.get("reviews", 0) for row in rows.values()),
    }


def paired_results(before, after):
    paired = [
        final_audio(after[k])
        - after[k]["speech_end"]
        - (final_audio(before[k]) - before[k]["speech_end"])
        for k in before
        if final_audio(before[k]) is not None and final_audio(after[k]) is not None
    ]
    return {
        "tasks": compare(before, after),
        "paired_change_ms": stats(paired),
        "earlier": sum(t < 0 for t in paired),
    }


def overlap(text):
    """Score an interruption only when the signal trigger was observed."""
    leading, marker, tail = text.partition("INTERRUPT on-overlap voice ")
    if not marker or not leading.rstrip().endswith("OVERLAP_READY"):
        raise ValueError("no overlapping speech")
    command, _, trace = tail.partition("\n")
    if " REVIEW " in text or " ERROR " in text:
        raise ValueError("unexpected review or error")

    def extract(pattern):
        found = re.findall(pattern, trace, flags=re.MULTILINE)
        if len(found) != 1:
            raise ValueError(f"expected one event for {pattern}")
        return found[0]

    clip, duration = map(int, extract(r"^(\d+) CLIP_MS (\d+)$"))
    onset = clip + 200
    end = onset + duration
    duck = int(extract(r"^(\d+) DUCK$"))
    flush = int(extract(r"^(\d+) FLUSH$"))
    heard, transcript = extract(r"^(\d+) HEARD (.+)$")
    mark, target = extract(
        r"^(\d+) STEP (?:highlight|circle|arrow) .* highlighted .* target (.+)$"
    )
    audio = int(extract(r"^(\d+) .*AUDIO$"))
    delay = int(extract(r"^\d+ SIGNAL_MS (\d+)$"))
    done = int(extract(r"^(\d+) +DONE false$"))
    playout = re.findall(
        r"^\d+ PLAYOUT samples=(\d+) stalls=(\d+) dry_ms=(\d+) span_ms=(\d+)$",
        trace,
        flags=re.MULTILINE,
    )
    if len(playout) != 2 or not (
        onset <= duck <= flush <= audio
        and end <= int(heard) <= int(mark) <= audio <= done
    ):
        raise ValueError("incomplete or inconsistent overlap clock")
    samples, stalls, dry, span = map(int, playout[-1])
    if abs(span - dry - samples / 24) > 1 or delay > span:
        raise ValueError("inconsistent playout")
    return {
        "transcript_match": command == transcript,
        "target": target,
        "duck_ms": duck - onset,
        "flush_ms": flush - onset,
        "recognition_ms": int(heard) - end,
        "mark_ms": int(mark) - end,
        "pcm_ms": audio - end,
        "signal_delay_ms": delay,
        "signal_ms": audio + delay - end,
        "done_ms": done - end,
        "stalls": stalls,
        "dry_ms": dry,
        "generated_ms": samples / 24,
    }


def report(folder):
    before, after, final = (
        cohort(folder / name) for name in ("before", "after", "final")
    )
    return {
        "before": summarize(before),
        "after": summarize(after),
        "final": summarize(final),
        "first_revision": paired_results(before, after),
        "last_revision": paired_results(after, final),
        "overall": paired_results(before, final),
        "outcomes": outcome_audit(
            final, json.loads((folder / "outcomes.json").read_text())
        ),
        "overlap": [
            overlap((folder / f"audible{i}-trace.txt").read_text()) for i in (1, 2)
        ],
    }


if __name__ == "__main__":
    print(json.dumps(report(Path(sys.argv[1])), indent=2))
