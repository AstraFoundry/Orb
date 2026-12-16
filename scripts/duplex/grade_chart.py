"""Check the saved PPTX offline. No connection to the desktop driver."""

import hashlib
import json
import sys
from pathlib import Path
from xml.etree import ElementTree as ET
from zipfile import ZipFile


def chart(path):
    def local(el):
        return el.tag.rpartition("}")[2]

    with ZipFile(path) as archive:
        candidates = [
            x
            for x in archive.namelist()
            if x.startswith("ppt/charts/chart") and x.endswith(".xml")
        ]
        if len(candidates) != 1:
            raise ValueError("expected one chart")
        doc = ET.fromstring(archive.read(candidates[0]))
        kind = next(e for e in doc.iter() if local(e).endswith("Chart"))
        values = []
        for series in kind.findall("{*}ser"):
            vals = series.find("{*}val")
            cats = series.find("{*}cat")
            values.append(
                {
                    "points": [float(v.text) for v in vals.findall(".//{*}pt/{*}v")],
                    "categories": [v.text for v in cats.findall(".//{*}pt/{*}v")],
                }
            )
        return {
            "file": path.name,
            "sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
            "kind": local(kind),
            "orientation": next(
                (a.get("val") for a in kind if local(a) == "barDir"), None
            ),
            "legend": doc.find(".//{*}legendPos").get("val"),
            "series": values,
        }


def grade(original, edited):
    before, after = chart(original), chart(edited)
    return {
        "source": before,
        "saved": after,
        "bar": after["kind"] == "barChart" and after["orientation"] == "bar",
        "right": after["legend"] == "r",
        "data_preserved": bool(before["series"])
        and before["series"] == after["series"],
    }


if __name__ == "__main__":
    result = grade(*map(Path, sys.argv[1:]))
    print(json.dumps(result, indent=2))
    if not all(result[k] for k in ("bar", "right", "data_preserved")):
        raise SystemExit(1)
