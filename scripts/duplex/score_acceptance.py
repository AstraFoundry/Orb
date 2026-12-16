"""Recheck Linux evidence offline. Keep assistance, speech and task results separate."""

import json
from collections import Counter
from pathlib import Path

import score_calendar
import score_capture
import score_choices
import score_drafts
import score_fields
import score_restore
import score_switches
import score_takeover
import score_transfer
import score_unseen
from compare_flows import outcome_audit
from report import load, stats


def outcomes(results):
    counts = Counter(results)
    if not counts or set(counts) - {"completed", "failed", "partial", "unresolved"}:
        raise ValueError("missing or unrecognized task outcome")
    counts.setdefault("completed", 0)
    return {"attempts": counts.total(), **counts}


def claims(rows, review):
    # Review only the final statement about the entire exercise. No ASR,
    # progress messages, actions or task rewards contribute to these labels.
    answers = [text for group in review.values() for text in group]
    if len(set(answers)) != len(answers) or set(answers) != {r["reply"] for r in rows}:
        raise ValueError("expected one review for each distinct final answer")
    index = {r["task"]: r for r in rows}
    if len(index) != len(rows):
        raise ValueError("duplicate task")
    labels = {
        label: [r["task"] for r in rows if r["reply"] in texts]
        for label, texts in review.items()
    }
    return outcome_audit(index, labels)


def browser(folder, transfer):
    rows = load(folder / "transfer", "all.jsonl")
    review = json.loads((folder / "acceptance/browser-review.json").read_text())
    run = transfer["browser"]
    return {
        "seed": run["seed"],
        "groups": {
            name: {
                key: run[name][key] for key in ("attempts", "full", "within_default")
            }
            for name in ("all", "workflows", "other")
        },
        "workflow_wins_over_three_runs": {
            key: len(names)
            for key, names in transfer["wins_across_builds_and_seeds"].items()
        },
        "reply_vs_reward": claims(rows, review),
        "speech_end_to_reward_ms": run["all"]["credit_ms"],
        "speech_end_to_final_pcm_ms": run["all"]["final_pcm_ms"],
    }


def recording(rows):
    rows = list(rows)
    single = [
        r["diagnostics"]
        for r in rows
        if r["outcome"] == "completed" and r["diagnostics"]["requests"] == 1
    ]
    return {
        **score_capture.summary(rows),
        "one_request_successes": {
            key: stats(d.get(key) for d in single)
            for key in ("reviews_through_save", "save_ms", "final_pcm_ms")
        },
    }


def score(folder):
    transfer = score_transfer.score(folder / "transfer")
    unseen = score_unseen.score(folder / "unseen")
    captures = score_capture.score(folder / "capture")
    calendar = score_calendar.score(folder / "calendar")
    charts = score_choices.outcomes(folder / "choices")
    drafts = score_drafts.score(folder / "drafts")["live"]
    switches = score_switches.native(folder / "switches")
    writer = score_fields.writer(folder / "fields" / "writer")
    takeover = score_takeover.score(folder / "takeover")
    grid = {
        "pass": "completed",
        "fail": "failed",
        "render review required": "unresolved",
    }
    return {
        "native_voice": {
            "observer_tasks": outcomes(unseen["observer_outcomes"].values()),
            "editor_initial": outcomes(
                v["outcome"] for v in transfer["tasks"].values()
            ),
            "editor_rechecks": outcomes(
                v["outcome"] for v in transfer["rechecks"].values()
            ),
            "settings": {
                k: switches[k]
                for k in (
                    "first_attempts",
                    "completed",
                    "failed",
                    "unresolved",
                    "recovered_with_help",
                )
            },
            "legend_initial": outcomes(v["result"] for v in charts["initial"].values()),
            "legend_extra_request": charts["extra_request"]["result"],
            "reschedules": outcomes(calendar["reschedules"].values()),
            "record_and_reply": recording(captures["trials"].values()),
            "writer": {k: v for k, v in writer.items() if k != "trials"},
            "undo": outcomes(score_restore.score(folder / "restore")["undo"].values()),
            "grid_save": outcomes(grid[drafts[k]["result"]] for k in score_drafts.GRID),
        },
        "voice_diagnostics": {
            "observer": {
                name: {
                    k: row[k]
                    for k in (
                        "first_end_to_pcm_ms",
                        "latest_end_to_pcm_ms",
                        "reviews",
                        "cancelled_before_input",
                    )
                }
                for name, row in unseen["speech"].items()
            },
            "successful_reschedule_end_to_pcm_ms": stats(
                turns[-1].get("first_end_to_pcm_ms")
                for name, outcome in calendar["reschedules"].items()
                if outcome == "completed" and (turns := calendar["turns"][name])
            ),
            "calendar_stale_approval": calendar["takeover"],
        },
        "host_only": {
            "navigation": {k: takeover[k]["all"] for k in ("before", "after", "paced")},
            "paced_stop_us": stats(takeover["paced"]["observed_stop_us"]),
            "window_switch_ink_pixels": takeover["window_switch"],
        },
        "browser_only": browser(folder, transfer),
    }


if __name__ == "__main__":
    print(
        json.dumps(
            score(Path(__file__).resolve().parents[2] / "docs/quality/duplex"), indent=2
        )
    )
