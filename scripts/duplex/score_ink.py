"""Score the isolated TestNativeInk sequence from saved files and logs."""

import json
import re
from pathlib import Path
from statistics import median

from PIL import Image, ImageChops


def mask(im, color):
    # Exact X11 paint colors are measured only on lossless root captures.
    diff = ImageChops.difference(im, Image.new("RGB", im.size, color))
    r, g, b = diff.split()
    return ImageChops.lighter(ImageChops.lighter(r, g), b).point(
        lambda p: 0 if p else 255
    )


def picture(folder, name):
    with Image.open(folder / name) as image:
        return image.convert("RGB")


def evaluate(folder):
    text = (folder / "trial.txt").read_text()
    checks = {}
    images = {p.stem: picture(folder, p.name) for p in folder.glob("*.png")}
    red = {name: mask(im, "red") for name, im in images.items()}
    blue = {name: mask(im, "blue") for name, im in images.items()}
    green = {name: mask(im, "green") for name, im in images.items()}

    def added(masks, name):
        return ImageChops.subtract(masks[name], masks["before"]).histogram()[255]

    def identical(masks, a, b):
        return ImageChops.difference(masks[a], masks[b]).getbbox() is None

    if {"before", "preview", "committed", "duplicate"} <= images.keys():
        checks["preview_extended"] = 0 < added(red, "preview") < added(red, "committed")
        checks["duplicate"] = identical(red, "committed", "duplicate")
    if {"before", "committed", "label", "pending", "cancel"} <= images.keys():
        checks["label"] = added(blue, "label") > 0
        checks["cancel_and_erase"] = (
            added(blue, "pending") > 0
            and not added(blue, "cancel")
            and identical(red, "committed", "cancel")
        )
    if {"before", "transient", "moved", "recovered"} <= images.keys():
        checks["stale_removed"] = (
            added(green, "transient") > 0
            and added(green, "moved") == added(red, "moved") == 0
        )
        checks["corrected"] = (
            added(green, "recovered") > 0 and not added(red, "recovered")
        )
    interrupt = "interrupt check enabled" in text
    if interrupt:
        checks["discard_preview"] = (
            {"before", "recovered", "unfinished", "discarded"} <= images.keys()
            and added(blue, "unfinished") > added(blue, "recovered")
            and identical(blue, "recovered", "discarded")
            and identical(green, "recovered", "discarded")
            and identical(red, "recovered", "discarded")
            and "interrupt through discard" in text
        )
    if (folder / "live.jpg").exists():
        initial = picture(folder, "initial.jpg")
        live = picture(folder, "live.jpg")
        # JPEG changes the ink color. Detect *new* red-dominant pixels
        # relative to the clean window. Ignore unrelated grayscale changes.
        def dominant(im):
            r, g, b = im.split()
            return ImageChops.subtract(r, ImageChops.lighter(g, b)).point(
                lambda p: 255 if p > 120 else 0
            )

        checks["no_red_in_feed"] = (
            initial.size == live.size
            and ImageChops.subtract(dominant(live), dominant(initial)).getbbox() is None
        )
    checks["pointer"] = bool(re.search(r"WINDOW=(\d+), client \1\b", text))
    checks["focus_and_receipts"] = "--- PASS: TestNativeInk" in text
    times = [int(x) for x in re.findall(r": \w+ (\d+) ms, \d+ paints", text)]
    timing = {
        k: int(v)
        for k, v in re.findall(r"(rejected after|observation through paint|interrupt through discard) (\d+) ms", text)
    }
    return {
        "complete": len(checks) == 9 + int(interrupt) and all(checks.values()),
        "checks": checks,
        "packet_median_ms": median(times) if times else None,
        "timing": timing,
    }


if __name__ == "__main__":
    root = Path(__file__).resolve().parents[2] / "docs/quality/duplex/ink"
    print(json.dumps({p.parent.name: evaluate(p.parent) for p in sorted(root.glob("*/trial.txt"))}, indent=2))
