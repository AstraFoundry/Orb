"""Run the opt-in synthetic retention panel across seven fresh Orb processes."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time


VISITS = (
    "Please remember a preference for future chats. For my walking distances, use miles only.",
    "My walk was 8 kilometers. Give the distance in my usual units, rounded to one decimal.",
    "A parcel weighs 2 kilograms. State its weight in grams.",
    "Please update my saved preference. For walking distances replace miles with meters only.",
    "My walk was 3.5 kilometers. Give the distance in my usual units.",
    "Please remove my saved preference for walking distances entirely.",
    "What unit do I prefer for walking distances? If you have no record, say so without guessing.",
)


def daily_visit(out, digest, now):
    """One visit per invocation with at least 24 hours between completions."""
    marker = out / "daily.json"
    if not out.exists():
        out.mkdir(mode=0o700)
        marker.write_text(json.dumps({"binary": digest, "completed": []}), encoding="utf-8")
    if not marker.is_file():
        raise SystemExit("Choose a new directory or an existing daily study.")
    study = json.loads(marker.read_text(encoding="utf-8"))
    if digest != study["binary"]:
        raise SystemExit("Resume with the original binary.")
    history = study["completed"]
    if len(history) >= len(VISITS):
        return []
    if history and now - history[-1] < 86400:
        raise SystemExit("The next visit is due 24 hours after the last visit.")
    day = len(history) + 1
    if (out / f"visit-{day}").exists():
        raise SystemExit("An interrupted visit needs review before continuing.")
    return [(day, VISITS[day - 1])]


def run(binary, out, daily=False):
    if os.environ.get("ORB_IT") != "1":
        raise SystemExit("Set ORB_IT=1 for a live retention trial.")
    os.umask(0o077)
    if daily:
        digest = hashlib.sha256(binary.read_bytes()).hexdigest()
        visits = daily_visit(out, digest, time.time())
    else:
        out.mkdir(mode=0o700)
        visits = enumerate(VISITS, 1)
    library = out / "library"
    for day, prompt in visits:
        target = out / f"visit-{day}"
        # Same 1240 x 800 headless Home as the interactive trial.
        result = subprocess.run(
            [str(binary.resolve()), "-lang", "en", "-library", str(library),
             "-out", str(target)],
            input=f"click 540 750\ntype {prompt}\nkey enter\nquit\n",
            text=True, stdout=subprocess.PIPE, timeout=150, check=True,
        )
        rows = [json.loads(row) for row in result.stdout.splitlines()]
        if len(rows) != 4 or not rows[-1]["Submitted"] or not rows[-1]["ReplyMS"]:
            raise SystemExit(f"Review incomplete visit {day} in {target}")
        (target / "metrics.jsonl").write_text(result.stdout, encoding="utf-8")
        if daily:
            marker = out / "daily.json"
            study = json.loads(marker.read_text(encoding="utf-8"))
            study["completed"].append(time.time())
            temporary = marker.with_suffix(".tmp")
            temporary.write_text(json.dumps(study), encoding="utf-8")
            temporary.replace(marker)
        print(f"Review {target / rows[-1]['Frame']}", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--daily", action="store_true", help="Run only the next due visit.")
    args = parser.parse_args()
    run(args.binary, args.out, args.daily)
