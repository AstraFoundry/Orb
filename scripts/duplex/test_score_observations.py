import json
import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from score_observations import score
from score_phases import recipe

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/observations"


class ReadCosts(unittest.TestCase):
    def test_archive(self):
        result = score(archive)
        self.assertEqual(result, json.loads((archive / "report.json").read_text()))
        self.assertEqual(set(result["outcomes"].values()), {"completed"})
        self.assertEqual(result["takeover_stop_ms"], 162)
        self.assertEqual(result["costs"]["warm1"]["reviews"], 10)
        self.assertEqual(result["costs"]["warm2"]["preview_total_ms"], 1502)
        self.assertEqual(result["comparison"]["picker"]["after_ms"], 38.1)

    def test_unverified_timings_leave_outcomes_intact(self):
        with TemporaryDirectory() as tmp:
            base = Path(tmp)
            folder = base / archive.name
            shutil.copytree(archive, folder)
            shutil.copytree(archive.parent / "calendar", base / "calendar")
            shutil.copytree(
                archive.parent / "corrections/state", base / "corrections/state"
            )
            (folder / "warm1.txt").unlink()
            (folder / "home-view.json").write_text("{}")
            (folder / "afterchange.json").write_bytes(
                (folder / "warmedit0.json").read_bytes()
            )
            results = score(folder)
            self.assertEqual(results["outcomes"], score(archive)["outcomes"])
            self.assertIsNone(results["costs"]["warm1"])
            self.assertIsNone(results["comparison"]["home"])
            self.assertIsNone(results["takeover_stop_ms"])

    def test_keeps_user_edit_and_units(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "saved.txt"
            original = (archive / "freshsaved.txt").read_text()
            for changed, expected in [
                ("5g", "completed"),
                ("5.0 grams", "completed"),
                ("50g", "failed"),
                ("5mg", "failed"),
                ("", "failed"),
            ]:
                path.write_text(
                    original.replace(
                        "Vanilla 5 g", "Vanilla " + changed if changed else ""
                    )
                )
                self.assertEqual(recipe(path, extra={"vanilla": 5}), expected)
