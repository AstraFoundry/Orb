"""Check scoring, clocks and coverage without browsers, models or a key."""

import json
import tempfile
import unittest
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path

from report import group, metrics, stats, success, write_report


class ReportTest(unittest.TestCase):
    def test_only_environment_outcome_earns_credit(self):
        self.assertTrue(
            success(
                {
                    "done": True,
                    "raw": 1,
                    "asr": "wrong",
                    "reply": "I cannot verify the result.",
                }
            )
        )
        self.assertFalse(
            success(
                {
                    "done": True,
                    "raw": 0,
                    "asr": "Please complete the exercise shown on the screen.",
                    "reply": "Done.",
                }
            )
        )

    def test_no_partial_credit_or_imputed_latency(self):
        rows = [
            {
                "done": True,
                "raw": 1,
                "episode_ms": 1001,
                "default_budget": 1000,
                "speech_end": 2000,
                "outcome": 2500,
                "first_pcm": 2200,
            },
            {"done": True, "raw": 0.99, "speech_end": 2000, "outcome": 2100},
            {"done": False, "raw": 1, "error": "voice_error"},
        ]
        result = group(rows)
        self.assertEqual(result["full"], 1)
        self.assertEqual(result["full_within_default"], 0)
        self.assertEqual(result["pcm_missing"], 2)
        self.assertEqual(result["pcm_before_result"], 1)
        self.assertEqual(result["first_pcm_ms"], stats([200]))
        self.assertEqual(result["full_credit_ms"], stats([500]))
        self.assertEqual(stats(range(1, 21)), {"n": 20, "median": 10.5, "p95": 19})

    def test_speech_start_and_end_are_distinct(self):
        elapsed = metrics(
            {"duck": 425, "flush": 625, "speech_end": 2500, "first_input": 4650}
        )
        self.assertEqual(elapsed["duck_ms"], 225)
        self.assertEqual(elapsed["flush_ms"], 425)
        self.assertEqual(elapsed["first_input_ms"], 2150)
        self.assertIsNone(elapsed["first_pcm_ms"])

    def test_archived_results_reproduce(self):
        archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex"
        with tempfile.TemporaryDirectory() as tmp, redirect_stdout(StringIO()):
            folder = Path(tmp)
            for trace in archive.glob("*.jsonl"):
                (folder / trace.name).write_bytes(trace.read_bytes())
            write_report(folder)
            for name in ("summary.json", "tasks.csv"):
                self.assertEqual(
                    (archive / name).read_bytes(), (folder / name).read_bytes()
                )
            base = folder / "s42-raw.jsonl"
            lines = base.read_text().splitlines()
            self.assertNotEqual(
                json.loads(lines[0])["task"], json.loads(lines[1])["task"]
            )
            lines[0] = lines[1]
            base.write_text("\n".join(lines))
            with self.assertRaises(AssertionError):
                write_report(folder)


if __name__ == "__main__":
    unittest.main()
