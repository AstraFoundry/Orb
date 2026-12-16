import json
import re
import unittest
from pathlib import Path
from shutil import copyfile, copytree
from tempfile import TemporaryDirectory
from zipfile import ZipFile

from score_choices import outcomes, score


class ChoiceTest(unittest.TestCase):
    archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/choices"

    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = copytree(self.archive, Path(tmp.name) / "choices")
        before = self.root.parent / "dialogs/confirmed.pptx"
        before.parent.mkdir()
        copyfile(self.archive.parent / "dialogs/confirmed.pptx", before)

    def test_first_attempts_and_recovery(self):
        data = score(self.root)
        self.assertEqual(data, json.loads((self.root / "report.json").read_text()))
        results = data["outcomes"]
        self.assertEqual(
            results["totals"], {"completed": 4, "failed": 2, "unresolved": 0}
        )
        self.assertEqual(results["initial"]["revise"]["result"], "failed")
        self.assertEqual(results["extra_request"]["result"], "completed")
        self.assertEqual(data["sessions"]["final"]["interrupted_click_ms"], [186])
        self.assertEqual(
            data["sessions"]["final"]["first_speech_end_to_reply_ms"], 86330
        )
        self.assertEqual(data["sessions"]["final"]["reply_pcm_ms"], [38189])
        self.assertEqual(data["sessions"]["change"]["lost_view_after_input"], 1)
        self.assertEqual(data["sessions"]["repeat"]["reviews_after_save"], 1)
        self.assertEqual(data["sessions"]["top"]["declined_or_expired"], 1)
        self.assertEqual(results["initial"]["top"]["result"], "completed")

    def test_speech_can_be_paraphrased_or_missing(self):
        before = score(self.root)
        log = self.root / "final.txt"
        transcript = re.sub(r"(?m) HEARD .*?$", " HEARD Left, save.", log.read_text())
        log.write_text(
            re.sub(r"(?m)^(\d+) .+AUDIO$", r"\1 Can't confirm.AUDIO", transcript)
        )
        self.assertEqual(before, score(self.root))
        log.unlink()
        data = score(self.root)
        self.assertEqual(before["outcomes"], data["outcomes"])
        self.assertEqual(data["sessions"]["final"]["timing"], "unresolved")

    def test_different_position_data_or_missing_artifact(self):
        copyfile(self.root / "top.pptx", self.root / "final.pptx")
        (self.root / "change.pptx").unlink()
        path = self.root / "region.pptx"
        part = "ppt/charts/chart1.xml"
        with ZipFile(path) as z:
            xml = z.read(part)
        self.assertIn(b">June<", xml)
        with ZipFile(path, "w") as z:
            z.writestr(part, xml.replace(b">June<", b">April<"))
        rows = outcomes(self.root)["initial"]
        self.assertEqual(rows["region"]["actual"], "b")
        self.assertEqual(rows["region"]["result"], "failed")
        self.assertEqual(rows["change"]["result"], "unresolved")
        self.assertEqual(rows["final"]["result"], "failed")
