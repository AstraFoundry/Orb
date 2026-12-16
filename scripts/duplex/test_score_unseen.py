import json
import unittest
from pathlib import Path

from score_unseen import score, sheet_change

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/unseen"


class UnseenResults(unittest.TestCase):
    def test_saved_result_and_timing(self):
        result = score(archive)
        self.assertEqual(result, json.loads((archive / "report.json").read_text()))
        self.assertEqual(result["saved_sheet"]["occupied"], 42)
        self.assertEqual(
            result["speech"]["sheet"]["cancelled_before_input"],
            [{"op": "drag", "ms": 190}],
        )
        self.assertEqual(result["observer_outcomes"]["folders"], "partial")
        receipts = result["component_probes"]
        self.assertEqual(receipts["markinventory"]["receipt"], "no_picture")
        self.assertEqual(receipts["nextinventory"]["receipt"], "withheld")
        self.assertEqual(receipts["ringrepeated"]["receipt"], "withheld")
        self.assertEqual(receipts["ringseason"]["receipt"], "drawn")

    def test_different_document_and_unedited_copy(self):
        original = archive / "Bundle.ods"
        self.assertEqual(sheet_change(original, original)["bold_after"], [])
        self.assertFalse(
            sheet_change(original, archive / "marks/Season.ods")["same_data"]
        )
