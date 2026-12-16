import importlib.util
import json
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from score_takeover import inspect_trace, score

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/takeover"


class TestTakeover(unittest.TestCase):
    @unittest.skipUnless(
        importlib.util.find_spec("PIL"), "install Pillow to inspect screenshots"
    )
    def test_timings_and_overlay(self):
        result = score(archive)
        self.assertEqual(result, json.loads((archive / "report.json").read_text()))
        self.assertEqual(result["after"]["all"]["changed"], 8)
        self.assertEqual(result["after"]["notes"]["changed"], 0)
        self.assertGreater(result["window_switch"]["oldwindow"][1], 0)
        self.assertEqual(result["window_switch"]["flushlast"][1], 0)

    def test_missing_evidence_or_unwanted_input_invalidates_trial(self):
        trace = (archive / "grid-paced1.trace").read_text()
        with TemporaryDirectory() as folder:
            path = Path(folder) / "trial.trace"
            for change in (
                trace.replace("sent 0", "sent 1"),
                trace.replace("stable true", "stable false"),
                trace.replace("STABLE_TREE true", "STABLE_TREE false"),
                trace.replace("STOP_US", "missing"),
                "INPUT_BEGIN key\n" + trace,
            ):
                path.write_text(change)
                with self.assertRaises(ValueError):
                    inspect_trace(path)
