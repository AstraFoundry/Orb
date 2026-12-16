"""Check guidance receipts independently of the desktop and chat model."""

import re
import unittest
from pathlib import Path

from score_guidance import analyze, report


class GuidanceTest(unittest.TestCase):
    def test_revision(self):
        trace = """PROMPT voice Press. | No, just circle.
5 CLIP_MS 2000
395 ONSET
900 HEARD Press.
910 STEP prime 0 editor observed reset false target
1300 ONSET
2800 HEARD No, just circle!
2810 STEP prime 0 editor observed reset false target
3300 STEP circle 4 editor highlighted reset false target Target
3400 Here.AUDIO
3410  DONE false
3500 PASS"""

        def score(text):
            return analyze(
                text, "voice Press. | No, just circle.", [("Target", "circle")]
            )

        result = score(trace)
        self.assertEqual(result["words"], 1)
        self.assertEqual(result["matched"], 1)
        self.assertEqual(result["onset"]["median"], 190)
        self.assertEqual(result["transcript"]["median"], 595)
        self.assertEqual(result["view"]["median"], 605)
        self.assertEqual(result["mark"]["median"], 1095)
        self.assertEqual(result["pcm"]["median"], 1195)
        for issue in [
            "3201 REVIEW snapshot Downloads",
            "3201 STEP click 1 editor input_delivered",
            "3201 STEP type 1 editor edit_verified",
            "3201 STEP record 0 editor saved: clip",
            "3201 STEP click 1 editor window_changed_after_input",
        ]:
            result = score(trace.replace("3300", issue + "\n3300"))
            self.assertEqual(result["matched"], 0)
            self.assertEqual(result["completed"], int(" REVIEW " in issue))
        self.assertEqual(
            score(trace.replace("STEP circle", "STEP arrow"))["matched"], 0
        )
        self.assertIsNone(
            score(trace.replace("target Target", "target Wrong"))["mark"]["median"]
        )
        with self.assertRaises(ValueError):
            score(trace.replace("3500 PASS", ""))

    def test_archive(self):
        archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/steering"
        results = report(archive)
        self.assertEqual(results["release"]["hit"], 4)
        self.assertEqual(results["qwenredirect"]["reviews"], 1)
        self.assertEqual(results["limited"]["matched"], 1)
        self.assertEqual(results["qwenbase"]["transcript"]["median"], 1332)

        self.assertEqual(results["onreview"]["cancellation"]["median"], 217)
        self.assertEqual(results["onreviewzh"]["cancellation"]["median"], 154)
        self.assertEqual(results["onreviewzh"]["matched"], 1)

    def test_playback_interruption(self):
        archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex"
        requests = (archive / "steering/on-audio.txt").read_text()

        def score(trace):
            return analyze(trace, requests, [("New Tab", None)])

        for name in ("overvoice", "overvoice2", "redirect1", "redirect2"):
            trace = (archive / "workflows" / f"{name}-trace.txt").read_text()
            result = score(trace)
            self.assertEqual(result["matched"], 1)
            different = score(
                re.sub(r"(?m)^(\d+ HEARD ).+$", r"\1different transcript", trace)
            )
            self.assertEqual(different["completed"], 1)
            self.assertEqual(different["words"], 0)
            self.assertEqual(different["matched"], 1)
            self.assertEqual(score(trace.replace("FLUSH", "missing"))["completed"], 0)
            self.assertEqual(
                score(trace.replace("target New Tab", "target Wrong"))["completed"], 0
            )
            self.assertEqual(
                score(re.sub(r"(?m)^\d+ HEARD .+$", "", trace))["completed"], 1
            )
            self.assertEqual(score(trace.replace("FLUSH", "missing"))["matched"], 0)
            self.assertEqual(
                score(trace.replace("target New Tab", "target Wrong"))["matched"], 0
            )
            with self.assertRaises(ValueError):
                score(trace.replace("AUDIO", "", 1))
        self.assertEqual(result["duck"]["median"], 217)
        self.assertEqual(result["flush"]["median"], 1318)
        self.assertEqual(result["pcm"]["median"], 4617)
