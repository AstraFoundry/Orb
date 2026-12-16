"""Score completed, read-only voice trials offline. Never loaded by the driver."""

import json
import re
import sys
from pathlib import Path

from report import stats


def normalize(text):
    return "".join(ch for ch in text.casefold() if ch.isalnum())


def analyze(trace, requests, expected):
    if not trace.rstrip().endswith(" PASS"):
        raise ValueError("trial did not finish")
    playback = any(line.startswith("on-audio voice ") for line in requests.splitlines())
    command = "on-audio voice " if playback else "voice "
    marker = ("INTERRUPT " if playback else "PROMPT ") + command
    prelude, *segments = trace.split(marker)
    if playback and (
        not prelude.rstrip().endswith("AUDIO")
        or len(segments) != 1
        or "REVIEW " in prelude
        or re.search(r"STEP (?!prime |observe )", prelude)
    ):
        raise ValueError("expected one interruption after read-only playback")
    prompts = [
        s.removeprefix(command) for s in requests.splitlines() if s.startswith(command)
    ]
    if not segments or [s.splitlines()[0] for s in segments] != prompts:
        raise ValueError("missing or out-of-order trial")
    rows = []
    for segment, prompt, goal in zip(segments, prompts, expected, strict=True):
        target, style, *ink = goal
        revision = re.findall(
            r"^INTERRUPT on-review voice (.+)$", segment, re.MULTILINE
        )
        clip = re.findall(r"^(\d+) CLIP_MS (\d+)$", segment, re.MULTILINE)
        if len(revision) > 1 or len(clip) != 1 + len(revision):
            raise ValueError("missing or unexpected audio")
        if revision:
            if "on-review voice " + revision[0] not in requests.splitlines():
                raise ValueError("wrong revision")
            prompt += " " + revision[0]
        elif "on-review voice " in requests:
            raise ValueError("missing interruption")
        start = int(clip[-1][0]) + 200
        end = start + int(clip[-1][1])

        def times(pattern, segment=segment):
            return [
                int(n) for n in re.findall(r"^(\d+) " + pattern, segment, re.MULTILINE)
            ]

        def elapsed(pattern, *, last=False, since=end):
            events = times(pattern)
            if events:
                return events[-1 if last else 0] - since

        heard = re.findall(r"^\d+ HEARD (.*)$", segment, re.MULTILINE)
        # A revision may be one transcript or two. Log word agreement and
        # measure latency to the last transcript and the view after it.
        final = elapsed("HEARD ", last=True)
        views = times(r".*?STEP (?:prime|observe) \d+ .*? observed ")
        views = [t - end for t in views if t >= end]
        marks = re.findall(
            r"^(\d+) .*?STEP (\w+) \d+ .*? highlighted .*? target (.*)$",
            segment,
            re.MULTILINE,
        )
        reviews = times(r".*?REVIEW ")
        cancellation = elapsed(r".*?STEP .*? interrupted ", since=start)
        cancelled = (
            bool(revision)
            and len(reviews) == 1
            and reviews[0] < start
            and cancellation is not None
            and cancellation >= 0
        )
        if cancelled:
            reviews = []
        effects = times(
            r".*?STEP .*?(?:input_delivered|edit_verified|edit_not_verified|delivery_unknown|saved:|capture_failed|window_changed_after_input)"
        )
        hit = len(marks) == 1 and marks[0][2] == target and int(marks[0][0]) >= end
        styled = hit and (style is None or marks[0][1] == style)
        if ink:
            colors = re.findall(r'^\d+ INK color="(.*?)"', segment, re.MULTILINE)
            styled = styled and colors == ink
        if revision:
            styled = styled and cancelled
        rows.append(
            {
                "completed": styled and not effects,
                "words": normalize(" ".join(heard)) == normalize(prompt),
                "hit": hit,
                "matched": styled
                and not reviews
                and not effects
                and bool(times(".* DONE false$")),
                "reviews": len(reviews),
                "effects": len(effects),
                "onset": elapsed("ONSET$", last=bool(revision), since=start),
                "cancellation": cancellation,
                "transcript": final,
                "view": views[0] if views else None,
                "mark": int(marks[0][0]) - end if hit else None,
                "pcm": elapsed(".*AUDIO$"),
            }
        )
        if playback:
            row = rows[-1]
            row["duck"] = elapsed("DUCK$", since=start)
            row["flush"] = elapsed("FLUSH$", since=start)
            row["done"] = elapsed(".* DONE false$")
            row["completed"] = (
                row["completed"]
                and row["flush"] is not None
                and 0 <= row["flush"] <= end - start + row["mark"]
            )
            row["matched"] = (
                row["matched"]
                and row["duck"] is not None
                and row["flush"] is not None
                and row["pcm"] is not None
                and row["transcript"] is not None
                and 0 <= row["duck"] <= row["flush"] <= end - start + row["transcript"]
                and 0 <= row["transcript"] <= row["mark"] <= row["pcm"] <= row["done"]
            )
    result = {
        "n": len(rows),
        **{
            key: sum(r[key] for r in rows)
            for key in ("completed", "words", "hit", "matched", "reviews", "effects")
        },
        **{
            key: stats(r[key] for r in rows)
            for key in ("onset", "transcript", "view", "mark", "pcm")
        },
    }
    if playback:
        for name in ("duck", "flush", "done"):
            result[name] = stats(r[name] for r in rows)
    if "on-review voice " in requests:
        result["cancellation"] = stats(r["cancellation"] for r in rows)
    return result


def report(folder):
    out = {}
    for suite, spec in json.loads((folder / "guidance.json").read_text()).items():
        requests = (folder / (suite + ".txt")).read_text()
        for name in spec["runs"]:
            trace = (folder / (name + "-trace.txt")).read_text()
            out[name] = analyze(trace, requests, spec["expected"])
            worker = re.search(r"^\d+ ASR (.+)$", trace, re.MULTILINE)
            out[name]["worker"] = worker[1] if worker else "Legacy streaming"
    return out


if __name__ == "__main__":
    print(json.dumps(report(Path(sys.argv[1])), indent=2))
