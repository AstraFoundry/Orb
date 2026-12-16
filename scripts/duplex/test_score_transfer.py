import json
import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from report import load
from score_transfer import browser, changed, score, trial

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/transfer"


class Transfer(unittest.TestCase):
    def test_replay(self):
        report = score(archive)
        self.assertEqual(report, json.loads((archive / "report.json").read_text()))
        self.assertEqual(report["tasks"]["coast"]["outcome"], "failed")
        self.assertEqual(report["rechecks"]["retry"]["outcome"], "completed")

    def test_whole_suite_only(self):
        rows = load(archive, "all.jsonl")
        for bad in [
            rows[1:],
            rows[:-1] + [rows[0]],
            rows[:-1] + [rows[-1] | {"seed": 0}],
        ]:
            with self.assertRaises(ValueError):
                browser(bad)
        altered = [r | {"asr": "other speech", "reply": "All done."} for r in rows]
        for name in ("all", "workflows", "other"):
            before, after = browser(rows)[name], browser(altered)[name]
            self.assertEqual(before["full"], after["full"])
            self.assertEqual(before["missed"], after["missed"])

    def test_changed_field_and_neighbors(self):
        def grade(saved):
            return changed("B: 4 kg\nA: 4 kg", "A: 4 kg", "A: 6 kg", saved)

        self.assertTrue(grade("B: 4 kg\nA: 6kg"))
        self.assertFalse(grade("B: 6 kg\nA: 4kg"))
        self.assertFalse(grade("B: 4 kg\nA: 6mg"))
        self.assertFalse(grade("B: 4 kg\nA: 6kg\nC: 2kg"))

    def test_early_save_and_unreviewed_answer(self):
        with TemporaryDirectory() as tmp:
            folder = shutil.copytree(archive / "native", Path(tmp) / "native")
            cases = json.loads((folder / "tasks.json").read_text())

            def grade(key):
                return trial(folder, key, cases[key], {})["outcome"]

            self.assertEqual(grade("unsure"), "unresolved")
            self.assertEqual(grade("room"), "completed")
            path = folder / "room-pending.txt"
            path.write_text(path.read_text().replace("24", "36"))
            self.assertEqual(grade("room"), "failed")
