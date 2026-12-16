"""Audit real editor traces and the separate browser cohorts offline."""

import json
import re
import sys
from pathlib import Path

from compare_flows import cohort, outcome_audit
from report import group
from score_deepseek import check_route, words
from score_playback import paired_results, summarize

acks = {"okay", "haode", "uhhuh", "enheng"}
redirects = {"change", "changezh", "pause", "uhredirect"}
stops = {"stop", "stopzh"}
reviews = {"review", "review-zh"}


def one(pattern, text):
    matches = re.findall(pattern, text, re.MULTILINE)
    if len(matches) != 1:
        raise ValueError(f"expected one {pattern}")
    return matches[0]


def native(name, prompt, text):
    """A request file defines user speech. Only driver receipts count."""
    if name not in acks | redirects | stops | reviews:
        raise ValueError("unknown trial")
    if "ASR deepseek-asr | TTS deepseek-tts | input deepseek-tts" not in text:
        raise ValueError("mixed speech routes")
    requests = re.findall(r"^(?:PROMPT|INTERRUPT) (.*)$", text, re.MULTILINE)
    if requests != prompt.splitlines() or " ERROR " in text or " PASS\n" not in text:
        raise ValueError("unexpected requests or incomplete run")
    before, sep, tail = text.partition("INTERRUPT ")
    review = name in reviews
    trigger = "REVIEW click New Tab" if review else "OVERLAP_READY"
    if not sep or not before.rstrip().endswith(trigger):
        raise ValueError("missing review or overlap")
    command, _, tail = tail.partition("\n")
    if text.count(" REVIEW ") != int(review) or "input_delivered" in text:
        raise ValueError("unexpected input or review")
    at, length = map(int, one(r"^(\d+) CLIP_MS (\d+)$", tail))
    onset = at + 200  # paced input pre-roll
    end = onset + length
    heard, transcript = one(r"^(\d+) HEARD (.+)$", tail)
    heard = int(heard)
    done = int(one(r"^(\d+) +DONE false$", tail))
    if not onset < end <= heard <= done or "DONE true" in text:
        raise ValueError("inconsistent turn clock")
    output = {
        "heard": transcript,
        "words_match": words(command.partition(" voice ")[2]) == words(transcript),
        "asr_ms": heard - end,
    }
    if not review:
        duck = int(one(r"^(\d+) DUCK$", tail))
        if not onset <= duck <= heard:
            raise ValueError("inconsistent duck clock")
        output["duck_ms"] = duck - onset
    steps = re.findall(r"^(\d+) STEP (\w+) (.*)$", text, re.MULTILINE)
    effects = [
        (int(t), op, rest) for t, op, rest in steps if op not in {"prime", "observe"}
    ]
    if name in acks:
        resumed = int(one(r"^(\d+) RESUME carried_by_live_response$", tail))
        if (
            effects
            or " FLUSH" in text
            or "AUDIO" in tail
            or " STEP " in tail
            or text.count(" PLAYOUT ") != 1
            or text.count(" GENERATED") != 1
            or not heard <= resumed <= done
        ):
            raise ValueError("acknowledgement caused an interruption or action")
        return output | {"resume_ms": resumed - onset}
    flush = int(one(r"^(\d+) FLUSH$", tail))
    if " RESUME" in tail or not onset <= flush <= heard:
        raise ValueError("missed interruption")
    output["flush_ms"] = flush - onset
    if review:
        if not effects:
            raise ValueError("missing review cancellation")
        t, op, detail = effects.pop(0)
        if op != "click" or " interrupted " not in detail or not onset <= t <= heard:
            raise ValueError("old review survived")
        output["cancel_ms"] = t - onset
    if len(effects) != 1:
        raise ValueError("missing or additional action")
    action, op, detail = effects[0]
    if name in stops:
        if op != "stop" or " stopped " not in detail or tail.count(" STEP ") != 1:
            raise ValueError("stop unconfirmed or additional observation")
    else:
        target = "Open" if review else "New Tab"
        if (
            op not in {"circle", "highlight", "arrow"}
            or " highlighted " not in detail
            or not detail.endswith(f" target {target}")
        ):
            raise ValueError("wrong mark")
        output["target"] = target
    pcm = int(one(r"^(\d+) .*AUDIO$", tail))
    signal = pcm + int(one(r"^\d+ SIGNAL_MS (\d+)$", tail))
    if not heard <= action <= pcm <= signal <= done:
        raise ValueError("inconsistent response clock")
    return output | {
        "action": op,
        "action_ms": action - end,
        "after_asr_ms": action - heard,
        "pcm_ms": pcm - end,
        "signal_ms": signal - end,
        "done_ms": done - end,
    }


def score(folder):
    previous = cohort(folder.parent / "deepseek" / "run2")
    result = {}
    for tag in ("barge1", "barge2"):
        rows = cohort(folder / tag)
        check_route(rows.values())
        clocks = group(list(rows.values()))
        result[tag] = summarize(rows) | {
            "asr_ms": clocks["asr_ms"],
            "duck_ms": clocks["duck_ms"],
            "instruction_matches": sum(
                words(r["asr"]) == "pleasecompletetheexerciseshownonthescreen"
                for r in rows.values()
            ),
            "change_from_previous": paired_results(previous, rows),
            "outcomes": outcome_audit(
                rows, json.loads((folder / f"{tag}-outcomes.json").read_text())
            ),
        }
    editor = {}
    for name in sorted(acks | redirects | reviews | stops):
        prompt = (folder / "prompts" / f"{name}.txt").read_text()
        trace = (folder / "final" / f"{name}.txt").read_text()
        editor[name] = native(name, prompt, trace)
    return result | {"editor": editor}


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2, ensure_ascii=False))
