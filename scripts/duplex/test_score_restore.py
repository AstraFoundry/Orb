import json
import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from score_restore import score

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/restore"


class Restoration(unittest.TestCase):
    def test_archive(self):
        report = score(archive)
        self.assertEqual(report, json.loads((archive / "report.json").read_text()))
        self.assertEqual(report["completed_undo"], 3)
        self.assertEqual(report["undo"]["undo"], "completed")
        self.assertFalse(report["timings"]["undo"]["restoration_receipt"])
        self.assertEqual(report["undo"]["final"], "failed")
        self.assertTrue(report["timings"]["repeat"]["restoration_receipt"])
        self.assertEqual(
            report["timings"]["repeat"]["cancelled"], [{"op": "key", "ms": 186}]
        )

    def test_use_verified_state(self):
        with TemporaryDirectory() as tmp:
            folder = shutil.copytree(archive, Path(tmp) / "app")
            (folder / "repeat.txt").unlink()
            self.assertEqual(score(folder)["undo"]["repeat"], "completed")
            self.assertIsNone(score(folder)["timings"]["repeat"])
            f = folder / "repeatrestored.json"
            old = f.read_text()
            f.write_text(old.replace("Cocoa 45", "Cocoa 40"))
            self.assertEqual(score(folder)["undo"]["repeat"], "failed")
            f.unlink()
            self.assertEqual(score(folder)["undo"]["repeat"], "unresolved")
            f.write_text(old)
            (folder / "repeatrestored.txt").write_text("Saved the wrong version")
            self.assertEqual(score(folder)["undo"]["repeat"], "failed")
