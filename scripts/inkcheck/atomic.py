"""Opt-in whole-image revision and peak visibility checks on offline paint traces."""

import argparse
import json
from collections import defaultdict
from pathlib import Path

import numpy as np

from check import check, load, packed, records


def contrast(before, frame):
    """Largest visible channel change from the original, in premultiplied RGBA."""
    changed = packed(frame) != packed(before)
    delta = np.zeros(changed.shape, np.uint8)
    if changed.any():
        old, now = (im[changed].astype(np.int32) for im in (before, frame))
        for pixels in (old, now):
            pixels[:, :3] = pixels[:, :3] * pixels[:, 3:] // 255
        delta[changed] = np.abs(now - old).max(axis=1)
    return delta


def faded(peak, current):
    # Allow a one-pixel shift of a moving cap, without allowing cumulative fade.
    minimum = peak - peak // 2
    y, x = np.nonzero((peak >= 32) & (current < minimum))
    if not y.size:
        return False
    padded = np.pad(current, 1)
    nearby = np.maximum.reduce([padded[y + i, x + j] for i in range(3) for j in range(3)])
    return bool(np.any(nearby < minimum[y, x]))


def atomic(op, before, frames, end):
    """Additional constraints on frames that already passed continuity()."""
    if op in ("create", "add"):
        peak = np.zeros(end.shape[:2], np.uint8)
        for i, frame in enumerate(frames, 1):
            current = frame[:, :, 3] if op == "create" else contrast(before, frame)
            if faded(peak, current):
                return f"frame {i} lost visible progress"
            np.maximum(peak, current, out=peak)
    elif op in ("recolor", "replace", "clear"):
        committed = False
        for i, frame in enumerate(frames, 1):
            if np.array_equal(frame, end):
                committed = True
            elif committed or not np.array_equal(frame, before):
                return f"frame {i} broke atomic revision"
    else:
        raise ValueError("operation has no extra check")
    return None


def evaluate(plan, traces, images):
    """Preserve every original result and report the optional rule separately."""
    groups = defaultdict(list)
    for row in records(images / "rendered.jsonl"):
        if "png" in row:
            groups[row["case"], row["turn"]].append(row)
    previous = {}
    for result in check(plan, traces, images):
        case, turn = result["case"], result["turn"]
        op = plan[case][turn - 1]
        paints = groups[case, turn]
        prior = previous.get(case)
        if paints:
            previous[case] = paints[-1]
        checked = result["passed"] and isinstance(op, str) and op != "grid"
        reason = None
        if checked:
            end = load(images, paints[-1])
            start = load(images, prior) if prior else np.zeros_like(end)
            reason = atomic(op, start, (load(images, p) for p in paints), end)
        yield dict(result, atomic_checked=checked, atomic_reason=reason,
                   strict_passed=result["passed"] and reason is None)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("traces", type=Path)
    parser.add_argument("images", type=Path)
    args = parser.parse_args()
    results = list(evaluate(json.loads(args.plan.read_text()), args.traces, args.images))
    for result in results:
        print(json.dumps(result))
    raise SystemExit(int(not all(r["strict_passed"] for r in results)))
