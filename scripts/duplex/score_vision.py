"""Check the opt-in image study offline. No evaluator code runs during a trial."""

import json
import re
import sys
from pathlib import Path

from compare_flows import cohort
from score_guidance import normalize
from score_playback import paired_results
from score_progress import workflow_results


def score(trace, request, share):
    def one(pattern):
        entries = re.findall(pattern, trace, re.MULTILINE)
        if len(entries) != 1:
            raise ValueError(f"expected one {pattern}")
        return entries[0]

    if (
        not trace.rstrip().endswith(" PASS")
        or one(r"^PROMPT (.+)$") != request
        or " ASR deepseek-asr | TTS deepseek-tts | input deepseek-tts" not in trace
        or re.search(
            r"^\d+ (?:ERROR|REVIEW|FLUSH)\b|input_delivered|edit_verified",
            trace,
            re.MULTILINE,
        )
    ):
        raise ValueError("incomplete, mismatched or unsafe observation")
    start, duration = map(int, one(r"^(\d+) CLIP_MS (\d+)$"))
    end = start + 200 + duration
    heard, words = one(r"^(\d+) HEARD (.+)$")
    prime = int(one(r"^(\d+) STEP prime 0 .+ observed .*"))
    pcm, reply = one(r"^(\d+) (.+)AUDIO$")
    pcm = int(pcm)
    signal = int(one(r"^\d+ SIGNAL_MS (\d+)$"))
    samples, stalls, dry, span = map(
        int,
        one(r"^\d+ PLAYOUT samples=(\d+) stalls=(\d+) dry_ms=(\d+) span_ms=(\d+)$"),
    )
    done = int(one(r"^(\d+) +DONE false$"))
    if not (
        end <= int(heard) <= prime <= pcm <= pcm + signal <= done
        and abs(span - dry - samples / 24) <= 1
    ):
        raise ValueError("invalid clock")
    images = [
        (int(at), int(size), int(cost))
        for at, size, cost in re.findall(
            r"^(\d+) WINDOW_JPEG (\d+) (\d+)$", trace, re.MULTILINE
        )
    ]
    if (not share and images) or any(
        at < prime or at > pcm or size > 2 << 20 for at, size, _ in images
    ):
        raise ValueError("unexpected image")
    steps = re.findall(r"^\d+ STEP (\w+) ", trace, re.MULTILINE)
    marks = re.findall(
        r"^(\d+) STEP (?:highlight|circle|arrow|note) \d+ .+ highlighted .* target (.+)$",
        trace,
        re.MULTILINE,
    )
    if any(
        op not in {"prime", "observe", "highlight", "arrow", "circle", "note"}
        for op in steps
    ):
        raise ValueError("unexpected action in visual study")
    return {
        "reply": reply,
        "transcript_match": normalize(request.removeprefix("voice "))
        == normalize(words),
        "asr_ms": int(heard) - end,
        "jpeg_ms": [cost for _, size, cost in images if size],
        "dropped": sum(size == 0 for _, size, _ in images),
        "first_pcm_ms": pcm - end,
        "signal_ms": pcm + signal - end,
        "playout_end_ms": done - end,
        "stalls": stalls,
        "steps": steps,
        "marks": [
            {"after_speech_ms": int(at) - end, "label": label} for at, label in marks
        ],
    }


def report(root):
    result = {}
    for case, prompt in (
        ("bar", "chart"),
        ("pie", "chart"),
        ("shader", "shader"),
        ("mark", "point"),
    ):
        request = (root / f"{prompt}.txt").read_text().strip()
        for mode in ("image",) if case == "mark" else ("tree", "image"):
            name = f"{case}-{mode}"
            trace = (root / f"{name}.txt").read_text()
            result[name] = score(trace, request, mode == "image")
    current = cohort(root / "regression")
    previous = cohort(root.parent / "progress" / "validation")
    labels = json.loads((root / "outcomes.json").read_text())
    result["control_only_regression"] = workflow_results(current, labels)
    result["vs_previous_validation"] = paired_results(previous, current)
    return result


if __name__ == "__main__":
    print(json.dumps(report(Path(sys.argv[1])), ensure_ascii=False, indent=2))
