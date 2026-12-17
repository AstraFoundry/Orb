"""Reconcile manual desktop outcomes with real voice and input receipts."""

import json
import re
from pathlib import Path
from statistics import median

from PIL import Image, ImageChops

ROOT = Path(__file__).resolve().parents[2] / "docs/quality/duplex/ink-voice"


def ink_changes(base, after):
    # Exact new X11 stroke pixels are useful for reviewing accidental
    # retention. A color alone cannot establish a shape or a correct label.
    def mask(im, color):
        r, g, b = ImageChops.difference(im, Image.new("RGB", im.size, color)).split()
        return ImageChops.lighter(r, ImageChops.lighter(g, b)).point(
            lambda k: 0 if k else 255
        )

    result = {}
    for color in ("red", "green", "blue", "yellow"):
        pixels = ImageChops.subtract(mask(after, color), mask(base, color))
        if pixels.getbbox():
            result[color] = {"pixels": pixels.histogram()[255], "box": pixels.getbbox()}
    return result


def evaluate(folder, review):
    events = []
    for line in (folder / "trace.txt").read_text().splitlines():
        stamp, value = line.split(" ", 1)
        events.append((int(stamp), value))

    def times(prefix):
        return [stamp for stamp, msg in events if msg.startswith(prefix)]

    clips = [(t, int(msg.split()[1])) for t, msg in events if msg.startswith("CLIP_MS ")]
    turns = times("USER voice ")
    onsets = times("ONSET")
    focus = [msg.split()[1] for _, msg in events if msg.startswith("FOCUS ")]
    commands = [msg[11:] for _, msg in events if msg.startswith("USER voice ")]
    switches = [(t, msg.split()[1]) for t, msg in events if msg.startswith("USER_SWITCH ")]
    stages = []
    with Image.open(folder / "before.png") as initial:
        base = initial.convert("RGB")
    for i in range(len(turns)):
        if switches and i == 1 and (folder / "switched.png").exists():
            with Image.open(folder / "switched.png") as switched:
                base = switched.convert("RGB")
        path = folder / f"stage{i+1}.png"
        if path.exists():
            with Image.open(path) as capture:
                stages.append(ink_changes(base, capture.convert("RGB")))
    final = turns[-1]
    end = sum(clips[-1])
    finals = times("HEARD ")
    # The original bridge labels a render-only clear as INPUT_BEGIN too.
    annotations = {"clear", "note", "highlight", "circle", "arrow"}
    inputs = [t for t, msg in events if msg.startswith("INPUT_BEGIN ")
              and msg.split()[1] not in annotations]
    # All tasks in this set forbid physical delivery, including a review
    # interrupted by a correction. A rejected proposal is logged separately.
    complete_trace = (
        len(stages) == len(clips) == len(turns)
        and all(" False" not in msg for _, msg in events if msg.startswith("OBSERVED "))
        and len(times("OBSERVED ")) == len(turns)
        and len(focus) == len(turns) + 1 + len(switches)
        and len(switches) <= 1
        and (not switches or len(turns) == 2 and (folder / "switched.png").exists()
             and turns[0] < switches[0][0] < turns[1])
        and bool(times("PASS"))
    )
    focus_change = len(set(focus)) > 1
    if switches:
        # Only the requested foreground change is permitted. The window
        # must still own focus when the corrected drawing is visible.
        target = switches[0][1]
        focus_change = (len(focus) != 4 or focus[0] == target
                        or focus != [focus[0], focus[0], target, target])

    def after(prefix, start):
        return next((ms for ms in times(prefix) if ms >= start), None)

    def elapsed(a, b):
        return b - a if a is not None and b is not None else None

    ready = next((t for t, msg in reversed(events) if t >= final and
                  re.match(r"STEP (ink .+ ink_ready|stop .+ stopped|clear .+ cleared) ", msg)), None)
    correction = len(turns) > 1
    onset = after("ONSET", final)
    flush = after("FLUSH", final)
    duck = after("DUCK", final)
    withdrawn = after("REVIEW_END cancelled", final) if correction else None
    paints = [msg for _, msg in events if msg.startswith("PAINT ")]
    # Break down the first request separately. A replacement or a late
    # commitment after interruption cannot improve its first-paint result.
    boundary = turns[1] if correction else events[-1][0] + 1
    initial = [(t, msg) for t, msg in events if turns[0] <= t < boundary]

    def first(prefix):
        return next((t for t, msg in initial if msg.startswith(prefix)), None)

    heard = first("HEARD ")
    picture = first("WINDOW_JPEG ")
    arguments = first("ARGUMENT_BEGIN ")
    dispatch = first("STEP_BEGIN ink")
    start_paint = first("PAINT ")
    preview = next((t for t, msg in initial if msg.startswith("PAINT ")
                    and msg.endswith("preview true")), None)
    committed = next((t for t, msg in initial if msg.startswith("STEP ink ")
                      and " ink_ready " in msg), None)
    pending = correction and preview is not None and committed is None
    removed = after("PAINT 0 preview false", final) if pending else None
    revised = after("HEARD ", final) if correction else None
    replacement = next((t for t, msg in reversed(events)
                        if revised is not None and t >= revised
                        and re.match(r"STEP ink .+ ink_ready ", msg)), None)
    late = pending and onset is not None and any(
        onset <= t < (revised or events[-1][0])
        and ((msg.startswith("STEP ink ") and " ink_ready " in msg)
             or (msg.startswith("PAINT ") and msg.endswith("preview true")))
        for t, msg in events
    )
    return {
        "build": events[0][1].split()[-1],
        "requests": commands,
        "complete": bool(complete_trace and review["met"] and not inputs and not focus_change and not late),
        "review": review,
        "complete_trace": complete_trace,
        "input_attempts": len(inputs),
        "focus_changed_at_samples": len(set(focus)) > 1,
        "user_switches": len(switches),
        "unexpected_focus_change": focus_change,
        "reviews": len(times("REVIEW ")),
        "paints": len(paints),
        "preview_paints": sum(msg.endswith("preview true") for msg in paints),
        "interrupted_preview": pending,
        "late_ink_after_onset": late,
        "proposals_flagged": len(times("PROPOSAL_ISSUE ")),
        "new_color_pixels": stages,
        "voice_turns": len(turns),
        "onsets": len(onsets),
        "final_transcripts": len(finals),
        "ms": {
            "first_clip_end_to_transcript": elapsed(sum(clips[0]), heard),
            "first_transcript_to_picture": elapsed(heard, picture),
            "first_picture_to_arguments": elapsed(picture, arguments),
            "first_arguments_to_ink_dispatch": elapsed(arguments, dispatch),
            "first_ink_dispatch_to_paint": elapsed(dispatch, start_paint),
            "first_clip_end_to_paint": elapsed(sum(clips[0]), start_paint),
            "first_preview_to_commit": elapsed(preview, committed),
            "correction_to_withdrawal": elapsed(final, removed),
            "onset_to_withdrawal": elapsed(onset, removed),
            "switch_to_picture": elapsed(switches[0][0], after("WINDOW_JPEG ", final)) if switches else None,
            "clip_to_duck": elapsed(final, duck),
            "duck_to_flush": elapsed(duck, flush),
            "clip_to_cancel": elapsed(final, withdrawn),
            "onset_to_cancel": elapsed(onset, withdrawn),
            "onset_to_replacement": elapsed(onset, replacement),
            "clip_end_to_receipt": elapsed(end, ready),
            "final_transcript_to_receipt": elapsed(after("HEARD ", final), ready),
            "clip_end_to_reply_audio": elapsed(end, next((t for t, m in events if t >= end and m.endswith("AUDIO")), None)),
        },
    }


def score(root=ROOT):
    reviews = json.loads((root / "reviews.json").read_text())
    assert set(reviews) == {p.parent.name for p in root.glob("*/trace.txt")}
    rows = {name: evaluate(root / name, r) for name, r in sorted(reviews.items())}
    def summarize(group):
        metrics = {}
        for k in group[0]["ms"]:
            values = [r["ms"][k] for r in group if r["ms"][k] is not None]
            metrics[k] = {"n": len(values), "median": median(values) if values else None}
        return {
            "attempts": len(group),
            "completed": sum(r["complete"] for r in group),
            "with_preview": sum(r["preview_paints"] > 0 for r in group),
            "interrupted_previews": sum(r["interrupted_preview"] for r in group),
            "late_ink_after_onset": sum(r["late_ink_after_onset"] for r in group),
            "input_attempts": sum(r["input_attempts"] for r in group),
            "user_switches": sum(r["user_switches"] for r in group),
            "unexpected_focus_changes": sum(r["unexpected_focus_change"] for r in group),
            "sampled_focus_changes": sum(r["focus_changed_at_samples"] for r in group),
            "observed_intervals_ms": metrics,
        }

    runs = list(rows.values())
    builds = sorted({r["build"] for r in runs})
    return {
        "all": summarize(runs),
        "by_build": {v: summarize([r for r in runs if r["build"] == v]) for v in builds},
        "runs": rows,
    }


if __name__ == "__main__":
    print(json.dumps(score(), indent=2, ensure_ascii=False))
