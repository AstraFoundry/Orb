#!/usr/bin/env python3
"""Join an explicit installed-trial schedule to observations, pixels and blind grades.

One JSON object per scheduled turn. Empty, failed or missing evidence remains
visible. This report never updates the installed grader or the source trials.
"""

import argparse
from collections import Counter
import csv
import json
from pathlib import Path


def read(path):
    return json.loads(path.read_bytes()) if path.is_file() else {}


def insert(index, key, item):
    if key in index:
        raise ValueError(f"duplicate evidence for {key}")
    index[key] = item


def observations(root, config):
    pixels, grades = {}, {}
    for path in config["pixels"]:
        for line in (root / path).read_text().splitlines():
            row = json.loads(line)
            if row.get("status") == "contributes":
                if (row.get("hidden") != 0 or not row.get("components")
                        or any(c["peak"] <= 2 or c["pixels"] < 1 for c in row["components"])):
                    raise ValueError("inconsistent component evidence")
            insert(pixels, Path(row["file"]).resolve(), row)
    for group in config["reviews"]:
        key = read(root / group["key"])
        for path in group["grades"]:
            with (root / path).open() as stream:
                for code, turn, grade, why in csv.reader(stream, delimiter="\t"):
                    if grade not in {"pass", "fail", "uncertain", "unscored"} or not why.strip():
                        raise ValueError(f"invalid grade in {path}")
                    target = Path(key[code]).resolve() / f"turn-{int(turn):02}.json"
                    insert(grades, target, (grade, why))
    return pixels, grades


def policy(spec):
    """Only an independently recorded plan can establish intended occlusion."""
    checks = spec.get("visibility", {})
    turns = {str(n) for n in range(1, spec["turns"] + 1)}
    if not isinstance(checks, dict) or not checks.keys() <= turns:
        raise ValueError("invalid visibility schedule")
    for turn, rule in checks.items():
        if (not isinstance(rule, dict) or not rule
                or not rule.keys() <= {"components", "occluded", "reveal_from"}
                or any(type(v) is not int or v < 0 for v in rule.values())
                or rule.get("components", 1) == 0):
            raise ValueError(f"invalid visibility rule for turn {turn}")
    for turn, rule in checks.items():
        source = rule.get("reveal_from")
        if source is not None and (source >= int(turn)
                                   or not checks.get(str(source), {}).get("occluded")):
            raise ValueError("expected an earlier scheduled occlusion")
    return checks


def restored(row):
    return Counter(c["restored"]["fingerprint"] for c in row["components"] if c["peak"] <= 2)


def visual_check(row, rule, previous):
    """A scheduled reveal checks every restored raster, including duplicates."""
    status = row.get("status", "missing")
    if status in {"missing", "error"}:
        return "missing", status
    parts = row.get("components", [])
    if not parts or status not in {"contributes", "occluded"}:
        return "fail", status
    if "components" in rule and len(parts) != rule["components"]:
        return "fail", "unexpected component count"
    if status == "occluded":
        hidden = [c for c in parts if c["peak"] <= 2]
        if (not 0 < len(hidden) < len(parts)
                or len(hidden) != row.get("hidden") or len(hidden) != row.get("occluded")
                or any(c.get("pixels", 0) < 1 for c in parts if c["peak"] > 2)
                or any(c.get("isolated_alpha", 0) <= 2
                       or c.get("restored", {}).get("peak", 0) <= 2
                       or c["restored"].get("pixels", 0) < 1
                       or len(c["restored"].get("fingerprint", "")) != 64 for c in hidden)):
            raise ValueError("inconsistent native occlusion evidence")
        if "occluded" not in rule:
            return "uncertain", "occlusion observed without a scheduled expectation"
    if rule.get("occluded", 0) != row["hidden"]:
        return "fail", "unexpected number of covered components"
    if "reveal_from" in rule:
        earlier, grade = previous[rule["reveal_from"]]
        if grade != "pass" or earlier.get("status") != "occluded":
            return "fail", "scheduled occlusion was not verified"
        exposed = Counter(c["exposed"] for c in parts if c["peak"] > 2 and "exposed" in c)
        if restored(earlier) - exposed:
            return "fail", "missing or changed restored pixels"
    return "pass", "matches visual plan"


def report(root, config, legacy=False):
    pixels, grades = observations(root, config)
    scheduled = set()
    for attempt in config["attempts"]:
        folder = (root / attempt["folder"]).resolve()
        planned_dirs = set()
        for scenario, spec in attempt["cases"].items():
            count = spec["turns"]
            if type(count) is not int or count <= 0 or type(spec["speech"]) is not bool:
                raise ValueError("expected a positive turn count")
            checks = {} if legacy else policy(spec)
            previous = {}
            candidates = [p for p in folder.glob(scenario + "-*") if p.is_dir() and p.name.rpartition("-")[0] == scenario]
            if len(candidates) > 1:
                raise ValueError(f"split duplicate attempts for {scenario} in {folder}")
            directory = candidates[0] if candidates else folder / scenario
            planned_dirs.add(directory)
            build = read(directory / "build.json")
            settings = read(directory / "settings.json")
            end = read(directory / "result.json")
            verified = (build.get("sha256") == attempt["sha256"]
                        and build.get("scenario") == scenario
                        and build.get("actor") == settings.get("model") == attempt["model"]
                        and build.get("speech") is spec["speech"] is settings.get("speech")
                        and settings.get("realtime") == "cascade"
                        and settings.get("visual") == "live"
                        and end.get("expected_turns") == count)
            for turn in range(1, count + 1):
                path = directory / f"turn-{turn:02}.json"
                if path in scheduled:
                    raise ValueError(f"reused observation {path}")
                scheduled.add(path)
                row = read(path)
                pixel = pixels.pop(path, {})
                status = pixel.get("status", "missing")
                evidence = {}
                original = "invisible" if status == "occluded" else status
                if legacy:
                    status = original
                else:
                    result, reason = visual_check(pixel, checks.get(str(turn), {}), previous)
                    previous[turn] = pixel, result
                    evidence = dict(visual_check=result, visual_reason=reason, legacy_pixels=original)
                grade, note = grades.pop(path, ("unscored", "No independent grade"))
                speech = spec["speech"]
                delivered = bool(row.get("input") and row.get("response")
                                 and row.get("interrupted") is False
                                 and row.get("delivery_error") == ""
                                 and (not speech or (row.get("pcm_samples", 0) > 0
                                                      and row.get("spoken", 0) > 0)))
                yield dict(attempt=attempt["name"], scenario=scenario, turn=turn,
                           file=str(path), speech=speech, verified=verified,
                           original_chain=end.get("machine_checks_passed"),
                           observed=bool(row), delivered=delivered,
                           execution=row.get("geometry_error") == "",
                           issue=row.get("geometry_error", "missing turn"),
                           events=row.get("events") or [],
                           delivery_issue=row.get("delivery_error", "missing turn"),
                           pixels=status, hidden=pixel.get("hidden"),
                           grade=grade, reason=note, **evidence)
            if set(directory.glob("turn-*.json")) - scheduled:
                raise ValueError(f"unscheduled turn in {directory}")
        if any(p.parent not in planned_dirs for p in folder.glob("*/build.json")):
            raise ValueError(f"unscheduled case in {folder}")
    if pixels or grades:
        raise ValueError("evidence remains outside the supplied schedule")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("--legacy", action="store_true", help="reproduce v1 all-visible inventory")
    args = parser.parse_args()
    rows = list(report(args.plan.parent, read(args.plan), legacy=args.legacy))
    if not rows:
        raise ValueError("empty schedule")
    for row in rows:
        print(json.dumps(row, ensure_ascii=False))
    return int(any(not all((r["verified"], r["original_chain"] is True, r["delivered"],
                            r["execution"], r["pixels"] == "contributes" if args.legacy
                            else r["visual_check"] == "pass", r["grade"] == "pass"))
                   for r in rows))


if __name__ == "__main__":
    raise SystemExit(main())
