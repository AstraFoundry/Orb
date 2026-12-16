import tempfile
import unittest
from pathlib import Path

from score_lines import changes, score, timing


class LinesTest(unittest.TestCase):
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/line-edits"

    def test_no_save_credit_for_buffer_edits(self):
        report = score(self.folder)
        for n in ("schedule", "zh", "layout"):
            self.assertEqual(
                report["artifacts"][n],
                {"disk_changed": False, "buffer_matches_disk": False},
            )
        for n in ("paced", "en", "fresh", "settled"):
            self.assertEqual(
                report["artifacts"][n],
                {"disk_changed": True, "buffer_matches_disk": True},
            )
        self.assertIsNone(timing(""))
        self.assertEqual(report["timings"]["layout"]["reviews"], 17)

    def test_missing_editor_and_changed_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp)
            (d / "Stations.txt").write_text("a")
            (d / "fresh.disk").write_text("wrong")
            result = changes(d, "fresh")
            self.assertTrue(result["disk_changed"])
            self.assertIsNone(result["buffer_matches_disk"])
