import unittest
from pathlib import Path

from score_deepseek import check_route, score


class DeepSeekTest(unittest.TestCase):
    def test_reject_mixed_route(self):
        rec = {
            "recognizer": "deepseek-asr",
            "speaker": "deepseek-tts",
            "input_voice": "deepseek-tts",
        }
        check_route([rec])
        for key in rec:
            with self.assertRaises(ValueError):
                check_route([rec | {key: "local"}])

    def test_cloud_evidence(self):
        base = Path(__file__).resolve().parents[2] / "docs/quality/duplex/deepseek"
        report = score(base)
        self.assertEqual(
            [r["transcript_match"] for r in report["overlap"]], [True, False]
        )
        self.assertTrue(all(report["slide"].values()))
        self.assertEqual(report["repeat"]["final_pcm_ms"]["n"], 39)
        self.assertEqual(len(report["readback"]["mismatches"]), 2)
        for name in ("dscorrect", "dscorrectzh"):
            self.assertTrue(report[name]["match"])
