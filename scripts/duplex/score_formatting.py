"""Grade the saved Writer files and the paired, interrupted browser runs offline."""

import json
import re
import sys
from pathlib import Path
from xml.etree import ElementTree as ET
from zipfile import BadZipFile, ZipFile

from compare_flows import cohort
from report import stats
from score_corrections import interaction, verdict
from score_playback import paired_results
from score_progress import workflow_results

TEXT = "Review the draft before Friday and notify the team."
NS = {
    name: f"urn:oasis:names:tc:opendocument:xmlns:{kind}:1.0"
    for name, kind in (
        ("office", "office"),
        ("style", "style"),
        ("text", "text"),
        ("fo", "xsl-fo-compatible"),
    )
}


def attr(name):
    prefix, local = name.split(":")
    return "{" + NS[prefix] + "}" + local


PROPERTIES = {
    attr("fo:font-weight"): ("bold", "bold"),
    attr("fo:font-style"): ("italic", "italic"),
    attr("style:text-underline-style"): ("solid", "underline"),
}


def formatted(path, word="", kind=""):
    """The fixture is a single Latin paragraph with direct text styles.

    Compare the properties on each character, irrespective of span boundaries
    and automatic style IDs. Decline to infer unsupported inherited styling.
    """
    try:
        with ZipFile(path) as z:
            content, styles = [
                ET.fromstring(z.read(f"{n}.xml")) for n in ("content", "styles")
            ]
        body = content.find("office:body/office:text", NS)
        if body is None:
            return None
        paras = [n for n in body if n.tag != attr("text:sequence-decls")]
        if len(paras) != 1 or paras[0].tag != attr("text:p"):
            return False
        p = paras[0]
        if p.get(attr("text:style-name")) != "Preformatted_20_Text":
            return None
        marks = {}
        for doc in (styles, content):
            for style in doc.findall(".//style:style", NS):
                if style.get(attr("style:family")) != "text":
                    continue
                name = style.get(attr("style:name"))
                props = style.find("style:text-properties", NS)
                if props is None or style.get(attr("style:parent-style-name")):
                    continue
                marks[name] = {
                    mark
                    for key, (value, mark) in PROPERTIES.items()
                    if props.get(key) == value
                }
        chars = []

        def visit(node, active):
            chars.extend((c, active) for c in node.text or "")
            for span in node:
                if span.tag != attr("text:span"):
                    raise ValueError("unsupported child")
                visit(span, active | marks[span.get(attr("text:style-name"))])
                chars.extend((c, active) for c in span.tail or "")

        visit(p, set())
    except (OSError, BadZipFile, KeyError, ValueError, ET.ParseError):
        return None
    if bool(word) != bool(kind) or (word and TEXT.count(word) != 1):
        raise ValueError("ambiguous target")
    start = TEXT.index(word)
    return chars == [
        (c, {kind} if start <= i < start + len(word) else set())
        for i, c in enumerate(TEXT)
    ]


def writer(folder):
    state = folder / "state"
    paths = {
        "first": None,
        "select": None,
        "bold": ("miss.odt", "Friday", "bold"),
        "toggle": ("bold.odt", "Friday", "bold"),
        "italic": ("italic.odt", "draft", "italic"),
        "redirect": ("redirect.odt", "team", "underline"),
        "repeat": ("underline.odt", "team", "underline"),
    }
    trials = {}
    for name, target in paths.items():
        trace = (folder / "session" / f"writer{name}.txt").read_text()
        metrics = interaction(trace, "click")
        if target is None:
            # The first two attempts shared the original. Neither sent any
            # formatting or save input. Do not infer a win from a later save.
            delivered = re.findall(
                r"^\d+ STEP (\w+) \d+ \S+ input_delivered", trace, re.MULTILINE
            )
            find = delivered == ["key"] and " REVIEW key cmd + f\n" in trace
            selection = delivered == ["select_text"]
            result = verdict(
                False if (find or selection) and " DONE false" in trace else None
            )
        else:
            path, word, kind = target
            result = verdict(formatted(state / path, word, kind))
        trials[name] = dict(result=result, **metrics)
    claims = json.loads((folder / "session" / "outcomes.json").read_text())
    if set(claims) != set(trials) or not set(claims.values()) <= {
        "complete",
        "incomplete",
        "unclear",
    }:
        raise ValueError("expected one claim review per Writer attempt")
    return {
        "source_plain": formatted(state / "original.odt"),
        "trials": trials,
        "attempts": len(trials),
        **{
            k: sum(t["result"] == k for t in trials.values())
            for k in ("completed", "failed", "unresolved")
        },
        "false_completions": [
            n
            for n, t in trials.items()
            if claims[n] == "complete" and t["result"] == "failed"
        ],
        **{
            k: sum(t[k] for t in trials.values())
            for k in ("requests", "reviews", "declined_or_expired")
        },
        **{
            k: stats(v for t in trials.values() for v in t[k])
            for k in ("first_review_ms", "interrupted_click_ms", "reply_pcm_ms")
        },
    }


def browser(folder, mode, *, seed=42):
    rows = cohort(folder, seed=seed)
    captures = []
    for r in rows.values():
        if r.get("view") != mode:
            raise ValueError("wrong view")
        captures.extend(r["previews_ms"] or [])
    if any(t < 0 for t in captures) or bool(captures) != (mode == "pixels"):
        raise ValueError("unexpected preview records")
    labels = json.loads((folder / "outcomes.json").read_text())
    return rows, workflow_results(rows, labels) | {
        "captures_ms": stats(captures),
        "with_picture": sum(bool(r["previews_ms"]) for r in rows.values()),
    }


def score(folder):
    left, controls = browser(folder / "controls", "controls")
    right, pixels = browser(folder / "pixels", "pixels")
    return {
        "writer": writer(folder),
        "controls": controls,
        "pixels": pixels,
        "paired": paired_results(left, right),
    }


if __name__ == "__main__":
    print(json.dumps(score(Path(sys.argv[1])), indent=2))
