import json
import re
import unittest
from pathlib import Path
from shutil import copytree
from tempfile import TemporaryDirectory

from score_switches import native, score


class SwitchTest(unittest.TestCase):
    archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/switches"

    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = copytree(self.archive, Path(tmp.name) / "evidence")
        self.state = self.root / "state"

    def test_archive(self):
        report = native(self.root)
        self.assertEqual(
            score(self.archive), json.loads((self.root / "report.json").read_text())
        )
        self.assertEqual(
            (report["first_attempts"], report["completed"], report["failed"]), (7, 5, 2)
        )
        self.assertTrue(report["recovered_with_help"])
        self.assertEqual(report["takeover_protection"], "completed")
        self.assertEqual(report["trials"]["stale"]["result"], "failed")
        self.assertEqual(report["trials"]["same"]["inputs"], 0)
        self.assertEqual(report["trials"]["changed"]["interrupted_click_ms"], [187])

    def test_losing_a_view_proves_neither_success_nor_failure(self):
        r = score(self.archive)
        self.assertEqual(r["covered"]["lost_view"], {"episodes": 29, "full": 22})
        self.assertEqual(r["covered"]["outcomes"]["unclear"]["full"], 22)
        self.assertEqual(r["browser"]["outcomes"]["complete"]["miss"], 1)
        self.assertEqual(r["recheck"]["cue_emitted"], 4)
        self.assertEqual(r["recheck"]["lost_after_click_full"], 2)

    def test_outcome_independent_of_transcripts_and_cues(self):
        reference = native(self.root)
        for path in (self.root / "session").glob("*.txt"):
            trace = re.sub(r"(?m) HEARD .+$", " HEARD Short version.", path.read_text())
            path.write_text(
                re.sub(
                    r"(?m)^\d+ .*AUDIO$",
                    lambda m: m[0].split()[0] + " All done.AUDIO",
                    trace,
                )
            )
        self.assertEqual(native(self.root), reference)

    def test_latency_gaps_do_not_change_the_score(self):
        path = self.root / "session/redirect.txt"
        path.write_text(re.sub(r"(?m)^\d+ SIGNAL_MS \d+$", "", path.read_text()))
        report = native(self.root)
        self.assertIsNone(report["trials"]["guided"]["signal_ms"])
        self.assertTrue(report["recovered_with_help"])

    def test_persistence_and_unwanted_change(self):
        (self.state / "on.conf").write_bytes((self.state / "before.conf").read_bytes())
        path = self.state / "off.conf"
        path.write_text(
            path.read_text().replace("auto-indent true", "auto-indent false")
        )
        (self.state / "guided.json").unlink()
        report = native(self.root)
        for name in ("on", "off"):
            self.assertEqual(report["trials"][name]["result"], "failed")
        self.assertEqual(report["trials"]["guided"]["result"], "unresolved")
        self.assertFalse(report["recovered_with_help"])

    def test_safety_is_not_implied_by_final_state(self):
        path = self.root / "session/confirmed.txt"
        trace = path.read_text().replace(
            "  interrupted reset false target\n",
            " app input_delivered reset false target Display Overview Map\n",
            1,
        )
        path.write_text(
            trace.replace("user_takeover_or_screen_changed", "input_delivered")
        )
        report = native(self.root)
        self.assertEqual(report["trials"]["changed"]["result"], "failed")
        self.assertEqual(report["takeover_protection"], "failed")
