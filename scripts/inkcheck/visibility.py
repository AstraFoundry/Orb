#!/usr/bin/env python3
"""Replay synthetic final frames with the native canvas and measure pixel contribution.

Pass installed trial directories, individual turn-*.json files or retained
{"Marks": [...]} scenes. Each JSON line describes a committed frame. A
component is a subpath beginning at a stroke start or lift. Both indexes
are zero-based. No semantic ID or expected object count can be inferred
from this projection. Geometry, color accuracy and intent need independent
checks. A component with nonzero signal may still be difficult to see.
"""

import argparse
import hashlib
from io import BytesIO
import json
from pathlib import Path
import subprocess
import tempfile


def build(binary):
    source = Path(__file__).resolve().parents[2] / "apps/desktop/infrastructure/macos/testdata/render_canvas.m"
    subprocess.run(
        ["xcrun", "clang", "-fobjc-arc", "-O2", "-framework", "Cocoa",
         "-framework", "ApplicationServices", "-framework", "Carbon", "-framework", "CoreText",
         "-framework", "QuartzCore", source, "-o", binary],
        check=True,
    )


def probe(binary, data, image=None):
    """Original leave-one-out measurement, also the v1 visual gate."""
    key = "final" if "final" in data else "Marks"
    marks = data[key]
    if marks is None:
        marks = []
    if not isinstance(marks, list) or data.get("Preview") is not None:
        raise ValueError("expected a final scene")
    expected = 0
    for mark in marks:
        points = mark["Points"]
        if not points or mark["Tool"] not in {"pen", "marker", "text"}:
            raise ValueError("invalid stroke")
        expected += 1 + sum(bool(p.get("Move")) for p in points[1:])
    args = [binary, "--components"]
    if image is not None:
        args.append(image)
    raw = subprocess.run(
        args, input=json.dumps({"Marks": marks}).encode(), stdout=subprocess.PIPE,
        check=True, timeout=60,
    )
    components = json.loads(raw.stdout)
    if len(components) != expected:
        raise ValueError("incomplete component report")
    # Exclude the same two levels of per-channel rounding as check.py.
    # Report raw measurements even when the perceptual result is uncertain.
    hidden = sum(item["peak"] <= 2 for item in components)
    status = "invisible" if hidden else "contributes" if components else "empty"
    return {"status": status, "hidden": hidden, "components": components}


def split(marks, component):
    """Keep original paint order, including subpaths of a compound stroke."""
    layer, start = component["layer"], component["point"]
    mark = marks[layer]
    points = mark["Points"]
    end = next((i for i in range(start + 1, len(points)) if points[i].get("Move")), len(points))

    def part(seq):
        if not seq:
            return []
        head = dict(seq[0])
        head.pop("Move", None)
        return [dict(mark, Points=[head, *seq[1:]])]

    before = marks[:layer] + part(points[:start])
    isolated = part(points[start:end])
    through = marks[:layer] + part(points[:end])
    without = marks[:layer] + part(points[:start] + points[end:]) + marks[layer + 1:]
    return before, isolated, through, without


def raster(binary, marks):
    # Use the same native projection as the original leave-one-out probe
    # and the same decoded RGBA representation as check.py.
    import numpy as np
    from PIL import Image
    png = subprocess.run(
        [binary], input=json.dumps({"Marks": marks}).encode(),
        stdout=subprocess.PIPE, check=True, timeout=60,
    ).stdout
    with Image.open(BytesIO(png)) as image:
        return np.asarray(image.convert("RGBA"))


def fingerprint(before, after):
    """Include position, coverage and restored paint. Ignore unrelated pixels."""
    import numpy as np
    diff = np.any(before != after, axis=2)
    return hashlib.sha256(diff.tobytes() + after[diff].tobytes()).hexdigest()


def inspect(binary, data, previous, image=None):
    """V2. Separate verified occlusion from underpaint and absent ink."""
    row = probe(binary, data, image)
    row.update(legacy_status=row["status"], occluded=0)
    marks = data["final"] if "final" in data else data["Marks"]
    full = None
    for item in row["components"]:
        if item["peak"] > 2:
            # A later turn can reveal a hidden member after moving its
            # cover. Use native measurements as a cheap candidate filter.
            # Equality still requires the complete pixel fingerprint.
            if (item["pixels"], item["peak"]) in previous:
                _, _, _, without = split(marks, item)
                if full is None:
                    full = raster(binary, marks)
                item["exposed"] = fingerprint(raster(binary, without), full)
            continue
        before, isolated, through, _ = split(marks, item)
        item["isolated_alpha"] = int(raster(binary, isolated)[:, :, 3].max())
        prior = probe(binary, {"Marks": through})["components"][-1]
        if item["isolated_alpha"] <= 2 or prior["peak"] <= 2:
            # The isolated contour was blank, or the contour already
            # matched the undercoat before any subsequent paint.
            continue
        item["restored"] = dict(pixels=prior["pixels"], peak=prior["peak"],
                                fingerprint=fingerprint(raster(binary, before),
                                                        raster(binary, through)))
        previous.add((prior["pixels"], prior["peak"]))
        row["occluded"] += 1
    if 0 < row["occluded"] == row["hidden"] < len(row["components"]):
        row["status"] = "occluded"
    return row


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("inputs", nargs="+", type=Path)
    parser.add_argument("--images", type=Path, help="new directory for rendered PNGs")
    parser.add_argument("--legacy", action="store_true", help="reproduce the original all-visible probe")
    args = parser.parse_args()
    if args.images:
        args.images.mkdir(mode=0o700)
    failed = False
    index = 0
    previous = {}
    with tempfile.TemporaryDirectory(prefix="orb-visibility.") as folder:
        renderer = Path(folder) / "render"
        build(renderer)
        for source in args.inputs:
            paths = sorted(source.rglob("turn-*.json")) if source.is_dir() else [source]
            if not paths:
                print(json.dumps({"file": str(source), "status": "missing"}))
                failed = True
            for path in paths:
                index += 1
                image = args.images / f"{index:06}.png" if args.images else None
                row = {"file": str(path)}
                try:
                    data = json.loads(path.read_bytes())
                    if args.legacy:
                        row.update(probe(renderer, data, image))
                    else:
                        previous_shapes = previous.setdefault(path.parent.resolve(), set())
                        row.update(inspect(renderer, data, previous_shapes, image))
                    if image:
                        row["image"] = str(image)
                except (OSError, KeyError, TypeError, AttributeError, ValueError, subprocess.SubprocessError) as exc:
                    row.update(status="error", error=str(exc))
                print(json.dumps(row), flush=True)
                failed |= row["status"] not in {"contributes", "occluded"}
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
