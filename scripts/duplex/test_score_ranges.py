import json
import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from score_ranges import score

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/ranges"


class ReviewedRanges(unittest.TestCase):
    def test_archive(self):
        report = score(archive)
        self.assertEqual(report, json.loads((archive / "report.json").read_text()))
        self.assertEqual(set(report["undo"].values()), {"completed"})
        self.assertEqual(set(report["saved"].values()), {"completed"})
        times = report["timing"]
        self.assertEqual(
            [times[k]["undo_reviews"] for k in ("previous", "direct", "guided")],
            [4, 2, 2],
        )
        self.assertEqual(times["second"]["replacements_bytes"], [[4, 4]])

    def test_equal_values_are_distinguished_by_ingredient(self):
        with TemporaryDirectory() as tmp:
            folder = shutil.copytree(archive, Path(tmp) / "ranges")
            (folder / "second.txt").unlink()
            self.assertEqual(score(folder)["saved"]["second"], "completed")
            path = folder / "secondsaved.txt"
            txt = path.read_text()
            path.write_text(txt.replace("50 g", "50g"))
            self.assertEqual(score(folder)["saved"]["second"], "completed")
            path.write_text(
                txt.replace("Sugar 45", "Sugar 50").replace("Cocoa 50", "Cocoa 45")
            )
            self.assertEqual(score(folder)["saved"]["second"], "failed")
            path.unlink()
            self.assertEqual(score(folder)["saved"]["second"], "unresolved")
