"""Collect anonymized trial metrics and independently reviewed decisions."""
import argparse
import json
from math import comb
from pathlib import Path
from statistics import mean, median

ROOT = Path(__file__).resolve().parents[2] / "docs/quality/orbtrial"
SUITE = json.loads((ROOT / "cases.json").read_text())
CASES = SUITE["cases"]


def require(ok, message):
    if not ok:
        raise ValueError(message)


def collect(folder):
    """Create an unscored review sheet. Never copy text or audio."""
    runs = {}
    for name, case in CASES.items():
        path = folder / name / "metrics.jsonl"
        if not path.exists():
            continue
        rows = [json.loads(line) for line in path.read_text().splitlines()]
        require(rows, f"{name} has no first frame")
        steps = []
        for i, row in enumerate(rows):
            require(row["Frame"] == f"{i:02d}.png", f"{name} missing frame")
            step = [row["Action"], row["ElapsedMS"], row["StepMS"]]
            if row["Submitted"]:
                step.extend(row[k] for k in ("FirstTextMS", "FirstAudioMS", "ReplyMS", "AudioBytes"))
            steps.append(step)
        run = dict(steps=steps, evidence="", ease=None, checks="?" * len(case["checks"]),
                   readers=[["????", "????"] for _ in case["frames"]])
        if len(rows) > 1 and "ObservedMS" in rows[1]:
            run["observed_ms"] = [0] + [row["ObservedMS"] for row in rows[1:]]
            run["understood_frame"] = None
        if "-fresh" in case["flags"]:
            run["home"] = next((i for i, row in enumerate(rows) if row["Onboarded"]), None)
        if "-worker" in case["flags"]:
            run["worker"] = [rows[-1][k] for k in ("Dispatches", "WorkerEnds", "TaskState")]
        runs[name] = run
    return dict(version=SUITE["version"], source="", date="", actor="gpt-6.1-terra",
                model="deepseek-flash", runs=runs)


def score(data):
    require(data["version"] == SUITE["version"], "incompatible suite")
    require(data["actor"] == "gpt-6.1-terra" and data["model"] == "deepseek-flash",
            "compare the same actor and model")
    require(all(data.get(x) for x in ("date", "source")), "date and revision required")
    runs = data["runs"]
    require(runs and runs.keys() <= CASES.keys(), "missing or unknown cases")
    passed, ease, audio, setup, votes, exposure = [], [], [], {}, [], {}
    for name, run in runs.items():
        case = CASES[name]
        checks = run["checks"]
        require(len(checks) == len(case["checks"]) and set(checks) <= {"1", "0"},
                f"{name} needs one decision per check")
        require(run["evidence"].strip() and type(run["ease"]) is int
                and run["ease"] in range(1, 8), f"{name} missing review")
        ease.append(run["ease"])
        steps = run["steps"]
        require(steps and steps[0][0:2] == ["screen", 0], f"{name} invalid initial frame")
        prev = 0
        for index, row in enumerate(steps):
            require(len(row) in (3, 7) and all(type(x) is int and x >= 0 for x in row[1:])
                    and row[1] >= prev, f"{name} invalid trace")
            require(row[0] in {"screen", "click", "move", "scroll", "type", "key", "speak"}
                    and (index == 0 or row[2] <= row[1] - prev + 1), f"{name} invalid action")
            if len(row) == 7:
                require(index > 0 and max(row[3], row[4]) <= row[5] <= row[2] + 1
                        and (row[6] > 0 or row[4] == 0), f"{name} invalid reply timing")
            prev = row[1]
        turns = [r for r in steps if len(r) == 7]
        if "observed_ms" in run:
            clock = run["observed_ms"]
            frame = run.get("understood_frame")
            require(len(clock) == len(steps) and clock[0] == 0 and
                    all(type(t) is int for t in clock) and clock == sorted(clock),
                    f"{name} invalid exposure timing")
            require(frame is None or (type(frame) is int and 0 <= frame < len(clock)),
                    f"{name} invalid self-report frame")
            exposure[name] = dict(understood_frame=frame,
                                  frame_ms=clock[frame] if frame is not None else None,
                                  reply_ms=clock[steps.index(turns[0])] if turns else None)
        spoken = [r for r in turns if r[0] == "speak" and r[6] > 0]
        audio.extend(r[4] for r in spoken)
        ok = "0" not in checks and len(steps) - 1 <= case["limit"]
        if "-fresh" in case["flags"]:
            home = run["home"]
            ok &= home is not None
            if home is not None:
                require(0 < home < len(steps) and (not turns or steps[home][1] <= turns[0][1]),
                        "invalid Home frame")
                start = steps[1][1] - steps[1][2]
                setup[name] = dict(home_ms=steps[home][1] - start,
                                   reply_ms=turns[0][1] - start if turns else None)
                if name in exposure:
                    exposure[name]["home_ms"] = run["observed_ms"][home]
        if "-worker" in case["flags"]:
            calls, ends, state = run["worker"]
            require(type(calls) is int and type(ends) is int and calls >= ends >= 0,
                    f"{name} invalid worker counts")
            ok &= ends > 0 and state == "completed" and bool(turns)
        if name in ("A", "D", "G", "H", "I"):
            ok &= any(r[0] == "type" for r in steps)
        if name in ("A", "D", "H", "I"):
            ok &= len(turns) >= len(case["frames"]) and all(t[0] != "speak" for t in turns)
        if name in ("B", "C"):
            ok &= len(spoken) >= len(case["frames"])
        if name == "G":
            ok &= bool(spoken) and any(t[0] != "speak" and t[1] > spoken[0][1] for t in turns)
        require(len(run["readers"]) == len(case["frames"]), f"{name} reader slots missing")
        for pair in run["readers"]:
            if pair is None:
                require(not ok, f"{name} missing reply for passing run")
                continue
            require(len(pair) == 2 and all(len(v) == 4 and set(v) <= {"0", "1"} for v in pair),
                    f"{name} incomplete reader votes")
            votes.append(pair)
        if ok:
            passed.append(name)
    out = dict(coverage=f"{len(runs)}/{len(CASES)}", missing=sorted(CASES.keys() - runs.keys()),
               passed=passed, failed=sorted(set(runs) - set(passed)), ease_mean=round(mean(ease), 2),
               ease_median=median(ease), setup=setup, voice_n=len(audio),
               voice_first_audio_median_ms=median(audio) if audio else None)
    if len(runs) == len(CASES):
        out["strict_percent"] = round(100 * len(passed) / len(runs), 1)
    if exposure:
        out["from_begin"] = exposure
    if votes:
        points = [sum(int(v[i]) for pair in votes for v in pair) for i in range(4)]
        out.update(reader_items=len(votes), points=points, per_axis_max=2 * len(votes),
                   language_percent=round(100 * sum(points) / (8 * len(votes)), 1),
                   agreed_bits=sum(x == y for a, b in votes for x, y in zip(a, b)))
    return out


def reliability(reviews):
    """Apply the tau-bench pass^3 estimator only to distinct traces of the same build."""
    require(reviews and len({r["source"] for r in reviews}) == 1, "use a single build")
    results = [score(r) for r in reviews]
    per_case = {}
    for name in CASES:
        attempts = [r["runs"][name] for r in reviews if name in r["runs"]]
        if not attempts:
            continue
        n = len(attempts)
        require(len({json.dumps(r["steps"]) for r in attempts}) == n, f"{name} repeated trace")
        successes = sum(name in result["passed"] for result in results)
        per_case[name] = dict(passes=successes, attempts=n,
                              pass3=comb(successes, 3) / comb(n, 3) if n >= 3 else None)
    covered = [v["pass3"] for v in per_case.values() if v["pass3"] is not None]
    out = dict(cases=per_case, pass3_coverage=f"{len(covered)}/{len(CASES)}")
    if len(covered) == len(CASES):
        out["pass3_percent"] = round(100 * mean(covered), 1)
    return out


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    choice = parser.add_mutually_exclusive_group()
    choice.add_argument("--collect", type=Path)
    choice.add_argument("--brief", choices=CASES)
    choice.add_argument("--review", type=Path, default=ROOT / "baseline.json")
    choice.add_argument("--cohorts", type=Path, nargs="+")
    args = parser.parse_args()
    if args.brief:
        print(CASES[args.brief]["brief"])
    elif args.collect:
        print(json.dumps(collect(args.collect), indent=2))
    elif args.cohorts:
        print(json.dumps(reliability([json.loads(p.read_text()) for p in args.cohorts]), indent=2))
    else:
        print(json.dumps(score(json.loads(args.review.read_text())), indent=2))
