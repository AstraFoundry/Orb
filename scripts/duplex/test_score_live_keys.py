import unittest
from pathlib import Path

from score_live_keys import audit

ROOT = Path(__file__).resolve().parents[2] / "docs/quality/duplex/live-keys"


class TestLiveKeys(unittest.TestCase):
    def test_no_replay_after_steering(self):
        first, revision = audit((ROOT / "publicgame.txt").read_text())
        self.assertEqual(first["moves"], ["left", "down"])
        self.assertEqual(revision["moves"], ["right", "left", "up"])
        self.assertEqual(revision["cancel_ms"], 186)
        self.assertEqual(revision["interrupted_key"], "left")

    def test_stop_time_and_safety(self):
        trace = (ROOT / "gamehalt.txt").read_text()
        stop = audit(trace)[-1]
        self.assertEqual(stop["cancel_ms"], 250)
        self.assertEqual(stop["stop_from_onset_ms"], 1916)
        self.assertEqual(stop["moves"], [])
        misheard = trace.replace("HEARD Stop.", "HEARD Shop.")
        self.assertFalse(audit(misheard)[-1]["transcript_match"])
        with self.assertRaises(ValueError):
            audit(misheard.replace("3583 STEP stop", "3583 absent"))
        for old, new in [
            ("interrupted", "input_delivered"),
            ("REVIEW key down", "REVIEW click Hint"),
            ("1917 FLUSH", "1 FLUSH"),
            ("STEP stop", "STEP click"),
            ("3583 HEARD", "10 HEARD"),
            ("1917 ONSET", "1917 ONSET\n1920 STEP type 2 app edit_verified"),
        ]:
            with self.subTest(old=old), self.assertRaises(ValueError):
                audit(trace.replace(old, new))
