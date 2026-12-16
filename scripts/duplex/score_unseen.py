"""Recheck recorded timing, native files and receipts without grading wording."""

import hashlib
import json
import re
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

from score_phases import turn_timing


def check_manifest(path):
    for line in path.read_text().splitlines():
        digest, item = line.split("  ", 1)
        if hashlib.sha256((path.parent / item).read_bytes()).hexdigest() != digest:
            raise ValueError(f"evidence mismatch in {item}")


def table(path):
    """Read populated cells in a small, flat Calc document with direct styles."""
    with zipfile.ZipFile(path) as archive:
        root = ET.fromstring(archive.read("content.xml"))
    prefix = "{urn:oasis:names:tc:opendocument:xmlns:"
    t, s, fo = (
        prefix + key + ":1.0}" for key in ("table", "style", "xsl-fo-compatible")
    )
    styles = {}
    for style in root.iter(s + "style"):
        if style.get(s + "family") == "table-cell":
            props = style.find(s + "text-properties")
            styles[style.get(s + "name")] = (
                props.get(fo + "font-weight") if props is not None else None
            )
    (sheet,) = root.iter(t + "table")
    cells, bold, formatting = {}, [], {}
    row_number = 1
    for row in sheet.iter(t + "table-row"):
        height = int(row.get(t + "number-rows-repeated", "1"))
        col = 0
        for cell in row.findall(t + "table-cell"):
            width = int(cell.get(t + "number-columns-repeated", "1"))
            value = "".join(cell.itertext())
            if value or cell.attrib.get(t + "formula"):
                if col + width > 26 or row_number + height > 1001:
                    raise ValueError("outside supported sample bounds")
                for r in range(row_number, row_number + height):
                    for c in range(col, col + width):
                        ref = f"{chr(65 + c)}{r}"
                        cells[ref] = (
                            value,
                            {
                                k: v
                                for k, v in cell.attrib.items()
                                if k
                                not in (t + "style-name", t + "number-columns-repeated")
                            },
                        )
                        name = cell.get(t + "style-name")
                        formatting[ref] = name
                        if styles.get(name) == "bold":
                            bold.append(ref)
            col += width
        row_number += height
    if not cells:
        raise ValueError("no populated cells")
    return cells, formatting, bold


def sheet_change(before, after):
    cells, formatting, bold = table(before)
    current, styles, result = table(after)
    return {
        "occupied": len(current),
        "same_data": cells == current,
        "bold_before": bold,
        "bold_after": result,
        "style_changes": sorted(
            key
            for key in formatting.keys() | styles.keys()
            if formatting.get(key) != styles.get(key)
        ),
    }


def probe(path):
    log = path.read_text()
    ms = re.search(r"dispatch_ms (\d+)", log)
    # The harness logs INK for attempts too. Require the successful host
    # response and actual driver dispatch, including on failed calls.
    invoked = re.findall(r"^INPUT_BEGIN (\w+)", log, re.MULTILINE)
    if invoked == ["circle"] and re.search(
        r"^STEP circle 0 \S+ highlighted ", log, re.MULTILINE
    ):
        outcome = "drawn"
    elif not invoked and "_unverified:" in log:
        outcome = "withheld"
    elif not invoked and "no picture" in log:
        outcome = "no_picture"
    else:
        raise ValueError(f"incomplete or unexpected trace in {path}")
    return {"receipt": outcome, "dispatch_ms": int(ms[1]) if ms else None}


def score(folder):
    marks = folder / "marks"
    for path in (
        folder / "manifest",
        marks / "probe-manifest",
        marks / "holdout-manifest",
    ):
        check_manifest(path)
    assessment = json.loads((folder / "assessment.json").read_text())
    timing = {
        name: turn_timing((folder / (name + ".txt")).read_text()) for name in assessment
    }
    change = sheet_change(folder / "Bundle.ods", folder / "sheet.ods")
    if assessment["sheet"]["outcome"] == "completed" and (
        not change["same_data"]
        or change["bold_before"]
        or change["bold_after"] != ["A1"]
        or change["style_changes"] != ["A1"]
    ):
        raise ValueError("saved result disagrees with the corrected request")
    return {
        "observer_outcomes": {k: v["outcome"] for k, v in assessment.items()},
        "saved_sheet": change,
        "speech": timing,
        "component_probes": {p.stem: probe(p) for p in sorted(marks.glob("*.trace"))},
    }


if __name__ == "__main__":
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/unseen"
    print(json.dumps(score(folder), indent=2))
