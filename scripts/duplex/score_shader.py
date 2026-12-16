"""Measure rendered differences and file state offline, independent of dialogue."""

import json
import re
import subprocess
import sys
from itertools import combinations
from pathlib import Path

from report import stats
from score_capture import video
from score_phases import turn_timing
from score_restore import editor


def samples(path):
    """Decode an unscaled still and sample the same lattice in each quadrant."""
    rgb = subprocess.check_output(
        [
            "ffmpeg",
            "-nostdin",
            "-v",
            "error",
            "-xerror",
            "-threads",
            "1",
            "-i",
            path,
            "-frames:v",
            "1",
            "-pix_fmt",
            "rgb24",
            "-f",
            "rawvideo",
            "-",
        ],
        timeout=15,
    )
    if len(rgb) != 480 * 480 * 3:
        raise ValueError("unexpected RGB frame size")
    return [
        bytes(
            rgb[3 * (480 * (y + dy) + x + dx) + ch]
            for y in range(3, 240, 6)
            for x in range(3, 240, 6)
            for ch in range(3)
        )
        for dy in (0, 240)
        for dx in (0, 240)
    ]


def difference(a, b):
    return round(sum(abs(i - j) for i, j in zip(a, b, strict=True)) / len(a), 3)


def distances(tiles):
    return [difference(a, b) for a, b in combinations(tiles, 2)]


def motion(first, second):
    return [difference(a, b) for a, b in zip(first, second, strict=True)]


def renders(folder):
    pairwise = {}
    changes = {}
    for stage in ("color", "axes", "grid", "alternate"):
        first, second = (samples(folder / f"{stage}{i}.png") for i in (1, 2))
        changes[stage] = motion(first, second)
        if stage == "grid":
            pairwise["grid1"] = distances(first)
            pairwise["grid2"] = distances(second)
    pairwise["tiled1"] = distances(samples(folder / "tiled1.png"))
    clip = folder / "grid.mp4"
    (stream,) = json.loads(
        subprocess.check_output(
            [
                "ffprobe",
                "-v",
                "error",
                "-show_entries",
                "stream=codec_type,width,height,duration,nb_frames",
                "-of",
                "json",
                clip,
            ],
            timeout=15,
        )
    )["streams"]
    return {
        "quadrant_pairs": pairwise,
        "between_stills": changes,
        "operator_clip": stream | {"unique_frames": video(clip)},
    }


def files(folder):
    def disk(name):
        return (folder / f"{name}.frag").read_bytes()

    def visible(name):
        field = editor(folder, name)
        if not field:
            raise ValueError(f"incomplete editor evidence for {name}")
        return (field[2] + "\n").encode()

    return {
        "initial_save_left_file_unchanged": disk("repeat") == disk("start"),
        "initial_buffer_modified": visible("repeat") != disk("start"),
        "new_edit_changed_buffer": visible("unsaved") != visible("repeat"),
        "unsaved_file_unchanged": disk("unsaved") == disk("start"),
        "saved_file_matches_prior_buffer": disk("alternate") == visible("unsaved"),
        "grid_matches_visible_editor": disk("grid") == visible("returned"),
    }


def effort(folder, names):
    turns = []
    declined = 0
    for name in names:
        trace = (folder / f"{name}.txt").read_text()
        if not trace.rstrip().endswith(" PASS"):
            raise ValueError("incomplete trace")
        declined += trace.count(" REVIEW_END false")
        for part in re.split(r"(?m)(?=^\d+ PROMPT voice )", trace)[1:]:
            turns.append(turn_timing(part))
    return {
        "requests": len(turns),
        "reviews": sum(t["reviews"] for t in turns),
        "declined": declined,
        "review_ms": sum(t["reviewed_steps_ms"]["operator"] for t in turns),
        "request_end_to_reply_pcm_ms": stats(t["latest_end_to_pcm_ms"] for t in turns),
        "outside_review_ms": stats(t["outside_review_ms"] for t in turns),
    }


def score(folder):
    return {
        "files": files(folder),
        "render": renders(folder),
        "assisted": effort(folder, ["session", "steer", "second", "pattern"]),
        "fresh": effort(folder, ["repeat"]),
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
