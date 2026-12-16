import json
import unittest
from pathlib import Path

from grade_chart import grade
from score_playback import final_audio, overlap, report, validate


class PlaybackTest(unittest.TestCase):
    def test_complete_synthesis_required(self):
        row = {
            "actions": [{"end": 8}],
            "response_done": 15,
            "audio_ms": 11,
            "captions": [
                {"text": "Checking.", "at": 1, "progress": True},
                {"text": "I stopped. Please check.", "at": 9},
            ],
            "synthesis": [
                {"text": "Checking.", "at": 1, "pcm": 4, "audio_ms": 4},
                {"text": "I stopped.", "at": 9, "pcm": 11, "audio_ms": 3},
                {"text": "Please check.", "at": 11, "pcm": 15, "audio_ms": 4},
            ],
        }
        validate(row)
        self.assertEqual(final_audio(row), 11)
        for variant in [
            {"synthesis": row["synthesis"][:1]},
            {"synthesis": row["synthesis"][:-1]},
            {"synthesis": row["synthesis"][-1:]},
            {"captions": row["captions"][:1]},
            {"actions": [{"end": 12}]},
        ]:
            self.assertIsNone(final_audio(row | variant))
        for variant in [{"response_done": 13}, {"audio_ms": 22}]:
            with self.assertRaises(ValueError):
                validate(row | variant)

    def test_archive(self):
        folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/playback"
        d = report(folder)
        self.assertEqual(d["before"]["final_pcm_ms"]["n"], 34)
        self.assertIn("search-engine", d["before"]["final_missing"])
        for entry in d["overlap"]:
            self.assertEqual(entry["target"], "New Tab")
            self.assertTrue(entry["transcript_match"])
            self.assertGreater(entry["signal_ms"], entry["pcm_ms"])
        trace = (folder / "audible1-trace.txt").read_text()
        with self.assertRaises(ValueError):
            overlap(trace.replace("OVERLAP_READY", ""))
        self.assertEqual(
            grade(folder / "Sales.pptx", folder / "Playback.pptx"),
            json.loads((folder / "chart.json").read_text()),
        )
        self.assertEqual(
            grade(folder / "Sales.pptx", folder / "Revision.pptx"),
            json.loads((folder / "revision.json").read_text()),
        )
        self.assertFalse(grade(folder / "Sales.pptx", folder / "Sales.pptx")["bar"])
        self.assertEqual(d["final"]["final_pcm_ms"]["n"], 39)
        for cohort in ("before", "after", "final"):
            self.assertEqual(
                d[cohort]["final_pcm_ms"]["n"] + len(d[cohort]["final_missing"]), 39
            )
