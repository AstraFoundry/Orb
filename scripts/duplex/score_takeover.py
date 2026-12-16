"""Audit motion takeover, navigation readback and visible mark lifetime."""

import json
import re
import statistics
from pathlib import Path


def inspect_trace(path):
    log = path.read_text()
    steps = re.findall(r"(?m)^STEP (\w+) elapsed_ms (\d+) sent (\d+) status (.+)$", log)
    checks = re.findall(r"(?m)^READBACK (\w+) changed (\w+) stable (\w+)$", log)
    calls = [int(x) for x in re.findall(r"(?m)^DISPATCH_MS (\d+)$", log)]
    stop = re.findall(r"(?m)^STOP_US (\d+)$", log)
    if (
        len(steps) != 3
        or len(checks) != 2
        or len(calls) != 2
        or len(stop) != 1
        or steps[0][0] != "handoff"
        or steps[0][2:] != ("0", "user_takeover_or_screen_changed: stop")
        or "STABLE_TREE true" not in log
        or not log.endswith("\nPASS\n")
        or log.count("INPUT_BEGIN key") != 2
        or log.count("INPUT_END key") != 2
        or not log.index("STABLE_TREE true") < log.index("INPUT_BEGIN key")
    ):
        raise ValueError(f"unconfirmed takeover or incomplete trial in {path.name}")
    for (key, _, sent, status), (name, changed, stable) in zip(
        steps[1:], checks, strict=True
    ):
        if (
            key != name
            or sent != "1"
            or not status.startswith("input_delivered")
            or stable != "true"
            or changed not in ("true", "false")
        ):
            raise ValueError(f"inconsistent readback in {path.name}")
    return {
        "stop_us": int(stop[0]),
        "elapsed_ms": [int(row[1]) for row in steps[1:]],
        "dispatch_ms": calls,
        "changed": sum(row[1] == "true" for row in checks),
    }


def summarize(trials):
    steps = [ms for trial in trials for ms in trial["elapsed_ms"]]
    dispatch = [ms for trial in trials for ms in trial["dispatch_ms"]]
    return {
        "handoffs": len(trials),
        "navigation_steps": len(steps),
        "changed": sum(trial["changed"] for trial in trials),
        "median_ms": statistics.median(steps),
        "max_ms": max(steps),
        "driver_median_ms": statistics.median(dispatch),
    }


def ink(path):
    from PIL import Image

    with Image.open(path) as im:
        # The disposable desktop has no pixels in the overlay's ink
        # color without a mark. Inspect the entire display, with no ROI.
        return sum(
            n
            for n, color in im.convert("RGB").getcolors(im.width * im.height)
            if color == (49, 136, 255)
        )


def score(folder):
    apps = ("list", "notes", "grid")
    report = {}
    for group in ("before", "after", "paced"):
        all_trials = []
        results = {}
        for name in apps:
            trials = [
                inspect_trace(folder / f"{name}-{group}{i}.trace") for i in (1, 2)
            ]
            results[name] = summarize(trials)
            all_trials.extend(trials)
        results["all"] = summarize(all_trials)
        if group == "paced":
            results["observed_stop_us"] = [trial["stop_us"] for trial in all_trials]
        report[group] = results
    if ink(folder / "plain.png"):
        raise ValueError("background uses the annotation color")
    report["window_switch"] = {
        name: [ink(folder / f"{name}-{stage}.png") for stage in ("ink", "other")]
        for name in (
            "oldwindow",
            "newwindow",
            "flushwindow",
            "flushrepeat",
            "flushlast",
        )
    }
    return report


if __name__ == "__main__":
    print(
        json.dumps(
            score(Path(__file__).resolve().parents[2] / "docs/quality/duplex/takeover"),
            indent=2,
        )
    )
