import unittest
from pathlib import Path

from score_navigation import measure

ROOT = Path(__file__).resolve().parents[2] / "docs/quality/duplex/navigation"


class TestNavigation(unittest.TestCase):
    def setUp(self):
        _, self.reverse, self.menu = (
            (ROOT / "trial-14.txt").read_text().split("PROMPT voice ")
        )
        self.chord = ["key ctrl + left"] * 2
        self.answer = "I see January 2027."

    def test_review_time_included(self):
        result = measure(self.reverse, self.chord, self.answer)
        self.assertEqual(result["first_pcm_ms"], 19903)
        self.assertEqual(result["review_to_receipt_ms"], [5230, 6250])
        self.assertEqual(result["last_receipt_to_pcm_ms"], 2867)
        self.assertEqual(len(result["jpeg_ms"]), 3)
        self.assertTrue(result["matching_asr"])
        result = measure(self.menu, ["click View"], "One option is Select Today.")
        self.assertEqual(len(result["review_to_receipt_ms"]), 1)

    def test_equivalent_readbacks_and_wrong_facts(self):
        for answer in ["January 2027", "It's January 2027.", "I see January 2027!"]:
            segment = self.reverse.replace(self.answer, answer)
            self.assertEqual(
                measure(segment, self.chord, "January 2027")["reply"], answer
            )
        for reply in [
            "Not January 2027.",
            "January 2026.",
            "I see January 2027 or February.",
        ]:
            with self.assertRaises(ValueError):
                measure(
                    self.reverse.replace(self.answer, reply), self.chord, "January 2027"
                )

    def test_reject_mismatched_or_partial_trace(self):
        for old, new in (
            ("ctrl + left", "ctrl + right"),
            ("WINDOW_JPEG", "missing"),
            ("input_delivered", "declined_or_expired"),
            ("January", "December"),
            ("REVIEW", "ignored"),
            ("23847 STEP", "0 STEP"),
            ("DONE false", "DONE true"),
        ):
            with self.subTest(old=old), self.assertRaises(ValueError):
                measure(self.reverse.replace(old, new, 1), self.chord, self.answer)
