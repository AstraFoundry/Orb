import unittest
from pathlib import Path

from score_turns import native, score

folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/turns"


class TurnTest(unittest.TestCase):
    def test_cohorts_and_editor(self):
        report = score(folder)
        self.assertEqual(len(report["editor"]), 12)
        self.assertEqual(sum(r["words_match"] for r in report["editor"].values()), 10)
        for name in ("barge1", "barge2"):
            self.assertEqual(report[name]["flush_ms"]["n"], 39)
        self.assertEqual(report["barge1"]["instruction_matches"], 39)
        self.assertEqual(report["barge2"]["instruction_matches"], 26)
        self.assertEqual(report["barge2"]["errors"], {"no_transcript": 1})
        self.assertEqual(report["barge2"]["final_missing"], ["login-user"])

    def test_reject_wrong_effect(self):
        for name, token, replacement in (
            ("review", " interrupted ", " input_delivered "),
            ("review-zh", "target Open", "target New Tab"),
            ("change", "target New Tab", "target Open"),
            ("okay", "RESUME", "FLUSH"),
            ("haode", "OVERLAP_READY", "NO_SIGNAL"),
            ("stop", "STEP stop", "STEP prime"),
            ("stopzh", " stopped ", " unconfirmed "),
        ):
            with self.subTest(name=name):
                prompt = (folder / "prompts" / f"{name}.txt").read_text()
                trace = (folder / "final" / f"{name}.txt").read_text()
                self.assertIn(token, trace)
                with self.assertRaises(ValueError):
                    native(name, prompt, trace.replace(token, replacement))
