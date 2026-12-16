import unittest
from pathlib import Path

from score_vision import score

ROOT = Path(__file__).resolve().parents[2] / "docs/quality/duplex/vision"


class TestVision(unittest.TestCase):
    def setUp(self):
        self.trace = (ROOT / "pie-image.txt").read_text()
        self.question = (ROOT / "chart.txt").read_text().strip()

    def test_real_voice_clock(self):
        result = score(self.trace, self.question, True)
        self.assertTrue(result["transcript_match"])
        self.assertGreater(result["first_pcm_ms"], result["asr_ms"])
        self.assertEqual(result["steps"], ["prime"])
        self.assertEqual(len(result["jpeg_ms"]), 1)

    def test_reject_unexpected_capture_or_missing_playback(self):
        with self.assertRaises(ValueError):
            score(self.trace, self.question, False)
        for what in ("PLAYOUT", "CLIP_MS", "SIGNAL_MS", "ASR deepseek-asr"):
            with self.assertRaises(ValueError):
                score(self.trace.replace(what, "absent"), self.question, True)

    def test_reject_unexpected_review(self):
        with self.assertRaises(ValueError):
            score("1 REVIEW key\n" + self.trace, self.question, True)
