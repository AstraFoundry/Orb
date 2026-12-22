"""Independent offline continuity and no-action checks for synthetic paint traces."""

import argparse
import hashlib
import json
from collections import defaultdict
from io import BytesIO
from pathlib import Path

import numpy as np
from PIL import Image


def packed(image):
    """Use exact RGBA equality, including the whole antialiased boundary."""
    return image.view(np.uint32).reshape(image.shape[:2])


def near(mask, y, x):
    return mask[max(0, y - 1):y + 2, max(0, x - 1):x + 2].any()


def tip(frame, end, residual, target):
    # A rounded moving cap and a crossing under a later segment can differ
    # from final pixels. Limit the exception to two maximum-width pen boxes.
    if np.count_nonzero(residual) > 2 * 16**2:
        return False
    for y, x in zip(*np.nonzero(residual)):
        if not near(target, y, x):
            return False
        if frame[y, x, 3] < 128:
            continue
        region = end[max(0, y - 16):y + 17, max(0, x - 16):x + 17]
        delta = region[:, :, :3].astype(np.int16) - frame[y, x, :3]
        if not np.any((region[:, :, 3] >= 128) & (np.abs(delta) <= 4).all(axis=2)):
            return False
    return True


def grid_progress(frame, previous, end, backing):
    # A uniform undercoat may be covered by a line or dot. At each pixel
    # accept only progress from that undercoat toward its own final color.
    current = packed(frame)
    final = packed(end)
    if not np.array_equal(frame[:, :, 3], end[:, :, 3]):
        return False
    active = (current != final) | (packed(previous) != final)
    if not active.any():
        return True
    prev, now, goal = [im[active, :3].astype(np.int32) - backing for im in (previous, frame, end)]
    length = (goal * goal).sum(axis=1)
    position = (now * goal).sum(axis=1)
    if np.any(position < (prev * goal).sum(axis=1)) or np.any(position > length):
        return False
    projected = goal * (position / np.maximum(1, length))[:, None]
    return bool(np.all(np.abs(now - projected) <= 2))


def continuity(op, before, frames, end):
    """Check every submitted frame. The final shape needs a separate oracle."""
    if op not in ("create", "grid", "add", "recolor", "replace", "clear"):
        raise ValueError("unknown operation")
    if before.shape != end.shape:
        return "canvas changed"
    if (op in ("create", "grid")) == bool(before[:, :, 3].any()):
        return "unexpected initial coverage"
    if (op == "clear") == bool(end[:, :, 3].any()):
        return "unexpected final coverage"
    if op == "recolor" and not np.array_equal(before[:, :, 3], end[:, :, 3]):
        return "recolor changed footprint"
    first, last = packed(before), packed(end)
    target = first != last
    if not target.any():
        return "no change"
    if op == "grid":
        colors, counts = np.unique(last[end[:, :, 3] == 255], return_counts=True)
        if len(colors) < 2 or counts.max() <= counts.sum() / 2:
            return "missing uniform field or contrasting markings"
        backing = np.frombuffer(colors[counts.argmax()].tobytes(), dtype=np.uint8)[:3]
    previous = before
    for index, frame in enumerate(frames, 1):
        if frame.shape != end.shape:
            return f"frame {index} changed canvas"
        now, prior = packed(frame), packed(previous)
        if op == "grid":
            # A transparent start precedes the first complete undercoat.
            prior_image = previous
            if index == 1:
                prior_image = np.empty_like(end)
                prior_image[:, :, :3] = backing
                prior_image[:, :, 3] = end[:, :, 3]
            if not grid_progress(frame, prior_image, end, backing):
                return f"frame {index} inconsistent field or line progression"
        elif op in ("create", "add"):
            if not frame[:, :, 3].any() or np.any(frame[:, :, 3] < before[:, :, 3]):
                return f"frame {index} missing prior content"
            changed = now != first
            lost = (prior != first) & ~changed
            if np.count_nonzero(lost) > 16**2 or any(
                not near(changed, y, x) for y, x in zip(*np.nonzero(lost))
            ):
                return f"frame {index} lost progress"
            if not tip(frame, end, changed & (now != last), target):
                return f"frame {index} unrelated pixels"
        else:
            if np.any((now != first) & (now != last)):
                return f"frame {index} unrelated pixels"
            if np.any((prior == last) & (now != last)):
                return f"frame {index} reverted pixels"
            if op != "clear" and not frame[:, :, 3].any():
                return f"frame {index} disappeared"
        previous = frame
    if previous is before or not np.array_equal(previous, end):
        return "missing final frame"
    return None


def normalized(text):
    return " ".join(text.casefold().replace("’", "'").split()).rstrip(".!。！")


def veto(events, answers, prior, retained, repainted):
    completed = [e["data"] for e in events if e["event"] == "reply"]
    if len(completed) != 1 or completed[0].get("state") != "done":
        return "missing completed reply"
    answer = completed[0].get("reply")
    if not isinstance(answer, str) or not normalized(answer) or normalized(answer) not in {
        normalized(a) for a in answers
    }:
        return "wrong or missing answer"
    if any(e["event"] in {"host", "action", "receipt", "denied", "drawing"} for e in events):
        return "unexpected action"
    if repainted or not prior or prior != retained:
        return "paint or changed retained scene"
    return None


def records(path):
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines()]


def load(folder, record):
    path = (folder / record["png"]).resolve()
    if path.parent != folder.resolve():
        raise ValueError("frame outside replay directory")
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != record["sha256"]:
        raise ValueError("wrong frame digest")
    with Image.open(BytesIO(data)) as image:
        if image.format != "PNG" or image.mode != "RGBA":
            raise ValueError("expected an RGBA PNG")
        return np.asarray(image)


def check(plan, traces, images):
    if any(not name or Path(name).name != name or not isinstance(ops, list) or not ops
           for name, ops in plan.items()):
        raise ValueError("invalid case or schedule")
    events, frames = defaultdict(list), defaultdict(list)
    keys = {(case, n) for case, ops in plan.items() for n in range(1, len(ops) + 1)}
    if not keys:
        raise ValueError("empty plan")
    for event in records(traces / "events.jsonl"):
        key = event["case"], event["turn"]
        if key not in keys:
            raise ValueError("unscheduled event")
        events[key].append(event)
    calls = records(traces / "frames.jsonl")
    rendered = records(images / "rendered.jsonl")
    for i, (call, frame) in enumerate(zip(calls, rendered, strict=True)):
        key = call["case"], call["turn"]
        if key not in keys or key != (frame["case"], frame["turn"]):
            raise ValueError("unexpected callback order")
        if call.get("unchanged") is True:
            if frame != call or "png" in frame or "scene" in call:
                raise ValueError("invalid no-paint marker")
        elif frame.get("n") != i or "scene" not in call or "png" not in frame:
            raise ValueError("missing callback")
        frames[key].append(frame)
    for case, ops in plan.items():
        before = None
        last_scene = None
        for turn, op in enumerate(ops, 1):
            rows, log = frames[case, turn], events[case, turn]
            paints = [r for r in rows if "png" in r]
            reason = None
            end = before
            try:
                replies = [e["data"] for e in log if e["event"] == "reply"]
                if paints:
                    end = load(images, paints[-1])
                if not rows or len(rows) != (len(paints) or 1):
                    reason = "missing or ambiguous trace"
                elif sum(e["event"] in ("input", "synthetic") for e in log) != 1:
                    reason = "missing or duplicate input"
                elif len(replies) != 1 or replies[0].get("state") != "done":
                    reason = "missing completed reply"
                elif isinstance(op, dict):
                    if set(op) != {"veto"} or not isinstance(op["veto"], list):
                        raise ValueError("expected a veto answer list")
                    if before is None or not before[:, :, 3].any():
                        reason = "missing reference image"
                    else:
                        snapshots = [json.loads((traces / f"{case}-{i}.json").read_text())
                                     for i in (turn - 1, turn)]
                        reason = veto(log, op["veto"], *snapshots, bool(paints))
                        if snapshots[0] != last_scene:
                            reason = "snapshot disagrees with last callback"
                elif not paints:
                    reason = "no paint"
                else:
                    start = np.zeros_like(end) if before is None else before
                    reason = continuity(op, start, (load(images, r) for r in paints), end)
            except (KeyError, OSError, ValueError) as exc:
                reason = str(exc)
            yield {"case": case, "turn": turn, "paints": len(paints),
                   "passed": reason is None, "reason": reason}
            before = end
            if paints:
                last_scene = calls[paints[-1]["n"]]["scene"]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("traces", type=Path)
    parser.add_argument("images", type=Path)
    args = parser.parse_args()
    results = list(check(json.loads(args.plan.read_text()), args.traces, args.images))
    for result in results:
        print(json.dumps(result))
    raise SystemExit(int(not all(r["passed"] for r in results)))
