"""Validate every measurement and summarize only observed events."""

import csv
import hashlib
import json
import math
import statistics
import sys
from collections import Counter
from pathlib import Path

here = Path(__file__).resolve().parent
expected = set((here / "workflows.txt").read_text().splitlines())
serial_tasks = set((here / "serial.txt").read_text().splitlines())


# Sorted HTML stems from MiniWoB++ revision 63ef788.
suite_sha256 = "4f910b90b32c7653e1734c23546cffeb5c27d3bd94390215e2332f6551620b8f"
cases = {
    "stop-en",
    "redirect-en",
    "edit-en",
    "stop-zh",
    "redirect-zh",
    "edit-zh",
    "ack-en",
    "ack-zh",
    "silence",
}


def stats(values):
    a = sorted(x for x in values if x is not None)
    if not a:
        return {"n": 0, "median": None, "p95": None}
    return {
        "n": len(a),
        "median": statistics.median(a),
        "p95": a[math.ceil(0.95 * len(a)) - 1],
    }


def load(folder, pattern):
    return [
        json.loads(line)
        for f in sorted(folder.glob(pattern))
        for line in f.read_text().splitlines()
    ]


def success(r):
    return r.get("done", False) and r.get("raw") == 1


def difference(r, end, start="speech_end"):
    if end in r and start in r:
        return r[end] - r[start]
    return None


def valid_task_clock(r):
    # The browser harness has a 75 s context. A Go zero-time subtraction
    # saturates to a huge positive number even if event order looks valid.
    keys = ("first_tool", "request", "first_input", "outcome")
    return all(0 <= r[k] <= 75_000 for k in keys if k in r) and all(
        0 <= a["at"] <= a["end"] <= 75_000 for a in r.get("actions") or []
    )


def metrics(r):
    return {
        "duck_ms": r["duck"] - 200 if "duck" in r else None,
        "flush_ms": r["flush"] - 200 if "flush" in r else None,
        "asr_ms": difference(r, "final"),
        "first_tool_ms": difference(r, "first_tool"),
        "first_input_ms": difference(r, "first_input"),
        "first_text_ms": difference(r, "first_text"),
        "first_pcm_ms": difference(r, "first_pcm"),
        "synthesis_to_pcm_ms": difference(r, "first_pcm", "tts_start"),
        "full_credit_ms": difference(r, "outcome") if success(r) else None,
        "response_done_ms": difference(r, "response_done"),
    }


def group(rows):
    wins = [r for r in rows if success(r)]
    return {
        "episodes": len(rows),
        "full": len(wins),
        "full_with_pcm": sum("first_pcm" in r for r in wins),
        "full_within_default": sum(
            r["episode_ms"] <= r["default_budget"] for r in wins
        ),
        "positive_partial": sum(0 < r.get("raw", 0) < 1 for r in rows),
        "not_finished": sum(not r.get("done") for r in rows),
        "errors": dict(Counter(r["error"] for r in rows if "error" in r)),
        "errors_after_8_or_more_actions": sum(
            "error" in r and len(r.get("actions") or []) >= 8 for r in rows
        ),
        "full_with_complete_reply": sum(
            "response_done" in r and "first_pcm" in r for r in wins
        ),
        "misses_after_8_or_more_actions": sum(
            not success(r) and len(r.get("actions") or []) >= 8 for r in rows
        ),
        "pcm_missing": sum("first_pcm" not in r for r in rows),
        "stale_audio": sum(bool(r.get("stale")) for r in rows),
        "pcm_before_result": sum(
            "first_pcm" in r and "outcome" in r and r["first_pcm"] < r["outcome"]
            for r in wins
        ),
        "spoken_trigger": dict(Counter(r.get("asr") for r in rows)),
        **{k: stats(metrics(r)[k] for r in rows) for k in metrics({})},
    }


def probes(rows):
    turn = [x for x in rows if x["expected"] == "interrupt"]
    ack = [x for x in rows if x["case"].startswith("ack-")]
    quiet = [x for x in rows if x["case"] == "silence"]
    return {
        "intentional": len(turn),
        **{
            k: stats(x.get(k) for x in turn)
            for k in ["duck", "flush", "dismiss", "partial"]
        },
        "ack_false_flush": sum("flush" in x for x in ack),
        "ack_review_cancelled": sum("dismiss" in x for x in ack),
        "ack_partial_after_flush": sum(
            "partial" in x and "flush" in x and x["partial"] > x["flush"] for x in ack
        ),
        "ack_partial_ms": stats(x.get("partial") for x in ack),
        "ack_count": len(ack),
        "silence_false_flush": sum("flush" in x for x in quiet),
        "silence_count": len(quiet),
        "missing_transcript": sum(not x["transcript"] for x in turn),
        "unexpected_input": sum("unexpected_input" in x for x in rows),
        "stale_pcm": sum("stale_pcm" in x for x in rows),
    }


def write_report(folder):
    base = load(folder, "s42-*.jsonl")
    spoken = load(folder, "flow-*.jsonl")
    serial = load(folder, "serial-*.jsonl")
    assert (
        len(serial) == len(serial_tasks) == 8
        and {r["task"] for r in serial} == serial_tasks
    )
    assert serial_tasks <= expected
    overlap = load(folder, "overlap.jsonl")
    names = sorted(r["task"] for r in base)
    assert len(base) == 130
    assert hashlib.sha256("\n".join(names).encode()).hexdigest() == suite_sha256
    assert (
        len(spoken) == len(expected) == 39 and {r["task"] for r in spoken} == expected
    )
    assert len(overlap) == 36
    assert {(x["case"], x["round"]) for x in overlap} == {
        (case, i) for case in cases for i in range(1, 5)
    }
    assert all(x["seed"] == 42 for x in base + spoken + serial)
    assert all("prelude_ms" not in x for x in base)
    assert all(
        "prelude_ms" in x or x.get("error") == "page_init" for x in spoken + serial
    )
    for row in base + spoken + serial:
        if not valid_task_clock(row):
            raise ValueError(f"invalid task clock for {row['task']}")
        assert not success(row) or row.get("episode_ms", 999999) <= 61000
        assert "flush" not in row or row["duck"] <= row["flush"]
        assert "first_pcm" not in row or row["audio_ms"] > 0
    pair = {x["task"]: x for x in base if x["task"] in expected}
    assert set(pair) == expected
    results = {
        "all": group(base),
        "workflows": group(list(pair.values())),
        "interrupted_workflows": group(spoken),
        "serial": group(serial),
        "serial_tasks_parallel": group(
            [x for x in spoken if x["task"] in serial_tasks]
        ),
        "controls": probes(overlap),
    }
    results["paired_outcomes"] = dict(
        Counter(
            ("pass" if success(pair[x["task"]]) else "miss")
            + "_to_"
            + ("pass" if success(x) else "miss")
            for x in spoken
        )
    )
    (folder / "summary.json").write_text(
        json.dumps(results, indent=2, sort_keys=True) + "\n"
    )
    with (folder / "tasks.csv").open("w", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(
            [
                "run",
                "task",
                "full_credit",
                "done",
                "raw",
                "default_budget_ms",
                "episode_ms",
                "tool_steps",
                "review_count",
                "error",
                *metrics({}),
            ]
        )
        for name, rows in [
            ("baseline", base),
            ("interruption", spoken),
            ("serial", serial),
        ]:
            for x in sorted(rows, key=lambda x: x["task"]):
                w.writerow(
                    [
                        name,
                        x["task"],
                        int(success(x)),
                        x.get("done"),
                        x.get("raw"),
                        x.get("default_budget"),
                        x.get("episode_ms"),
                        len(x.get("actions") or []),
                        x.get("reviews"),
                        x.get("error"),
                        *metrics(x).values(),
                    ]
                )
    print(json.dumps(results, indent=2))


if __name__ == "__main__":
    write_report(Path(sys.argv[1]))
