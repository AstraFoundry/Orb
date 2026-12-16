import unittest
from pathlib import Path

from score_drafts import CASES, GRID, checks, inputs, score


class DraftEvidence(unittest.TestCase):
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/drafts"

    def test_saved_file_is_required(self):
        live = score(self.folder)["live"]
        self.assertTrue(all(live[k]["result"] == "fail" for k in GRID))
        self.assertTrue(live["lights"]["buffer_changed"])
        self.assertFalse(live["lights"]["saved_change"])
        self.assertEqual(live["lights"]["result"], "fail")
        self.assertEqual(live["bars"]["result"], "pass")
        self.assertEqual(live["slots"]["lengths"], [7, 7])

    def test_replays_have_no_live_task_credit(self):
        data = list(inputs(self.folder))
        self.assertEqual(len(data), len(CASES))
        self.assertTrue(all(d["before"] != d["after"] for d in data))
        self.assertEqual(data[0]["request"], data[2]["request"])
        batches = score(self.folder)["replay"]["read_only"]
        self.assertTrue(all(len(batch) == 3 for batch in batches.values()))
        with self.assertRaises(ValueError):
            checks(self.folder, "judgments.txt", CASES)
