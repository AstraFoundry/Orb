import json
import unittest
from pathlib import Path

from score_plans import assess, score
from score_restore import editor


class PlanEvidence(unittest.TestCase):
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/plans"

    def test_operator_review_requires_both_artifacts(self):
        reviews = json.loads((self.folder / "reviews.json").read_text())
        for name in ("trip", "rail"):
            review = reviews[name]
            original = (self.folder / review["source"]).read_bytes()
            value = editor(self.folder, name)[2]
            self.assertEqual(assess(original, b"other", value, review), "fail")
            negative = dict(review, intent_met=False)
            self.assertEqual(assess(original, original, value, negative), "fail")
            self.assertEqual(
                assess(original, original, value + "!", review), "review required"
            )
            self.assertEqual(
                assess(b"other", original, value, review), "review required"
            )

    def test_recovery_and_cancellation_are_separate(self):
        results = score(self.folder)
        shader = results["shader"]
        self.assertFalse(shader["feedback"]["disk_changed"])
        self.assertTrue(shader["follow_up_save"]["matches_previous_buffer"])
        self.assertEqual(results["documents"]["stop"]["result"], "pass")
        self.assertFalse(results["documents"]["rail"]["playout_finished"])
