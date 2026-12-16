"""Offline observations only. No project, labels or task state go to Orb."""

import json
import math
import re
import statistics
import subprocess
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

from compare_flows import cohort
from report import success
from score_capture import clock
from score_playback import paired_results
from score_progress import workflow_results

START, END = "00:15:50.000", "00:16:00.667"
OUTPUT = "I Love Me.mp4"


def properties(node):
    values = {p.attrib["name"]: p.text for p in node.findall("property")}
    if len(values) != len(node.findall("property")):
        raise ValueError("ambiguous property")
    return values


def verify_project(root, stage):
    """Check the actual cut and effect scope, including the render job."""
    profile = root.find("profile")
    if int(profile.attrib["frame_rate_num"]) != 3 * int(
        profile.attrib["frame_rate_den"]
    ):
        return False
    if stage == "render":
        (clip,) = root.findall("chain")
        if Path(root.find("consumer").attrib["target"]).name != OUTPUT or (
            clip.get("in"),
            clip.get("out"),
        ) != (START, END):
            return False
    else:
        track = root.find("playlist[@id='playlist0']")
        entries = [
            (e.get("producer"), e.get("in"), e.get("out"))
            for e in track.findall("entry")
        ]
        if (
            entries
            != [("chain0", "00:00:00.000", "00:15:49.667"), ("chain1", START, END)]
            or track.find("blank") is not None
        ):
            return False
        if [t.get("producer") for t in root.findall("tractor/track")] != [
            "background",
            "playlist0",
        ]:
            return False
        clip = root.find("chain[@id='chain1']")
        if (
            properties(root.find("chain[@id='chain0']"))["resource"]
            != properties(clip)["resource"]
        ):
            return False
    if Path(properties(clip)["resource"]).name != "Interview.mp4":
        return False
    filters = clip.findall("filter")
    expected = {"split": 0, "color": 1, "gain": 2, "render": 2}[stage]
    if len(filters) != expected or filters != root.findall(".//filter"):
        return False
    effects = {}
    for f in filters:
        if (f.get("in"), f.get("out")) != (START, END):
            return False
        values = properties(f)
        if values.get("disable", "0") != "0":
            return False
        effects[values["mlt_service"]] = values
    if expected:
        hue = effects.get("avfilter.hue", {})
        if [float(hue.get(k, "nan")) for k in ("av.s", "av.h", "av.b")] != [1.3, 0, 0]:
            return False
    return expected < 2 or float(effects.get("volume", {}).get("level", "nan")) == 2


def ffmpeg(*args):
    return subprocess.check_output(
        ["ffmpeg", "-nostdin", "-hide_banner", "-xerror", *args, "-f", "null", "-"],
        stderr=subprocess.STDOUT,
        text=True,
        timeout=30,
    )


def level(path):
    # Decode the mono source and the stereo export into the same channel layout.
    result = ffmpeg(
        "-i",
        path,
        "-vn",
        "-af",
        "aformat=sample_rates=48000:channel_layouts=stereo,volumedetect",
    )
    (val,) = re.findall(r"mean_volume: (-?[\d.]+) dB", result)
    return float(val)


def similarity(artifact, ref, transform):
    # Pair frames by ordinal. Matroska and MP4 have different time bases.
    result = ffmpeg(
        "-i",
        artifact,
        "-i",
        ref,
        "-filter_complex",
        f"[1:v]settb=1/3,setpts=N,{transform}[ref];[0:v]settb=1/3,setpts=N[out];[out][ref]psnr",
        "-an",
    )
    ((mean, low),) = re.findall(r"PSNR y:.* average:([\d.]+) min:([\d.]+)", result)
    return round(float(mean), 2), round(float(low), 2)


def media(folder):
    ref = folder / "reference.mkv"
    path = folder / OUTPUT
    if not path.is_file():
        return {"verified": False, "reason": "missing export"}
    raw = subprocess.check_output(
        ["ffprobe", "-v", "error", "-show_streams", "-of", "json", path], timeout=20
    )
    streams = json.loads(raw)["streams"]
    video, audio = sorted(streams, key=lambda s: s["codec_type"], reverse=True)
    if (
        (video["codec_type"], audio["codec_type"]) != ("video", "audio")
        or video["width"] != 480
        or video["height"] != 270
        or int(video["nb_frames"]) != 33
        or any(abs(float(s["duration"]) - 11) > 0.05 for s in streams)
    ):
        return {"verified": False, "reason": "unexpected streams or range"}
    gain = round(level(path) - level(ref), 2)
    baseline, _ = similarity(path, ref, "null")
    graded, low = similarity(path, ref, "hue=s=1.3")
    return {
        "verified": abs(gain - 2) <= 0.3 and low > 30 and graded > baseline,
        "frames": 33,
        "seconds": float(video["duration"]),
        "audio_seconds": float(audio["duration"]),
        "gain_db": gain,
        "original_psnr_db": baseline,
        "graded_psnr_db": graded,
        "worst_graded_frame_db": low,
    }


def diagnostics(folder):
    runs = {}
    for trace in sorted(folder.glob("*.txt")):
        if trace.name == "shotcut.txt":
            continue
        text = trace.read_text()
        turns = text.split("PROMPT voice ")[1:]
        delays = []
        for turn in turns:
            if " REVIEW " in turn:
                _, _, _, delay = clock(turn)
                delays.append(delay)
        runs[trace.stem] = {
            "requests": len(turns),
            "reviews": text.count(" REVIEW "),
            "declined_or_expired": text.count("declined_or_expired:"),
            "interrupted": len(re.findall(r"STEP .*?  interrupted reset", text)),
            "stale_clicks": len(re.findall(r"STEP click \d+ +screen_changed:", text)),
            "first_review_ms": delays,
        }
    delays = [d for r in runs.values() for d in r["first_review_ms"]]
    totals = {
        k: sum(r[k] for r in runs.values())
        for k in (
            "requests",
            "reviews",
            "declined_or_expired",
            "interrupted",
            "stale_clicks",
        )
    }
    return totals | {
        "reviewed_turns": len(delays),
        "median_first_review_ms": statistics.median(delays),
        "p95_first_review_ms": sorted(delays)[math.ceil(0.95 * len(delays)) - 1],
        "runs": runs,
    }


def prompts(rows):
    """Stratify by generated input duration, never by the recognition result."""
    counts = {}
    for r in rows.values():
        duration = r.get("speech_end")
        key = "unknown" if duration is None else str(duration - 200)
        group = counts.setdefault(key, {"tasks": 0, "full": 0, "regenerated": 0})
        group["tasks"] += 1
        group["full"] += int(success(r))
        group["regenerated"] += int("regenerated_input_ms" in r)
    return dict(sorted(counts.items()))


def score(folder):
    report = {}
    stages = {}
    for name in ("split", "color", "gain", "render"):
        try:
            stages[name] = verify_project(
                ET.parse(folder / f"{name}.mlt").getroot(), name
            )
        except (OSError, ET.ParseError, ValueError, KeyError, AttributeError):
            stages[name] = None
    report["project_checks"] = stages
    try:
        report["export"] = media(folder)
    except (OSError, subprocess.SubprocessError, ValueError, KeyError):
        report["export"] = {
            "verified": None,
            "reason": "media verification unavailable",
        }
    report["interaction"] = diagnostics(folder)
    previous = cohort(folder.parent / "capture/readback")
    for label in ("scroll", "context", "guarded", "input"):
        rows = cohort(folder / label)
        audit = json.loads((folder / label / "outcomes.json").read_text())
        report[label] = workflow_results(rows, audit) | {
            "vs_previous": paired_results(previous, rows),
            "input_duration_ms": prompts(rows),
        }
        previous = rows
    return report


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
