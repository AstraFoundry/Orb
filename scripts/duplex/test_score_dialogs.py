import json
import re
import unittest
from pathlib import Path
from shutil import copyfile, copytree
from tempfile import TemporaryDirectory
from zipfile import ZipFile

from score_dialogs import outcomes, score, slide


class NativeDialogsTest(unittest.TestCase):
    archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/dialogs"

    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = copytree(self.archive, Path(tmp.name) / "dialogs")
        for relative in ("playback/Sales.pptx", "fields/writer/before.odt"):
            dst = self.root.parent / relative
            dst.parent.mkdir(parents=True)
            copyfile(self.archive.parent / relative, dst)

    def test_archive_and_routing(self):
        data = score(self.root)
        self.assertEqual(data, json.loads((self.root / "report.json").read_text()))
        self.assertEqual(data["cancelled_click_ms"], [187])
        self.assertEqual(data["takeover"], "completed")
        self.assertEqual(data["outcomes"]["initial"]["blocked"], "failed")
        self.assertEqual(
            data["outcomes"]["additional_requests"]["resumed"], "completed"
        )
        self.assertEqual(
            [
                flag
                for item in data["sessions"].values()
                for flag in item["save_requested_in_dialog"]
            ],
            [False] * 6,
        )

    def test_caption_and_transcript_do_not_score_the_task(self):
        before = score(self.root)
        for path in self.root.glob("*.txt"):
            text = re.sub(
                r"(?m) HEARD .*?$", " HEARD Different wording.", path.read_text()
            )
            path.write_text(re.sub(r"(?m)^(\d+) .+AUDIO$", r"\1 Done.AUDIO", text))
        self.assertEqual(before, score(self.root))

    def test_artifact_missing_or_wrong(self):
        (self.root / "linked.odt").unlink()
        copyfile(self.root / "original.odt", self.root / "helped.odt")
        data = outcomes(self.root)
        self.assertEqual(data["unresolved"], 1)
        self.assertEqual(data["completed"], 2)
        self.assertEqual(data["additional_requests"]["helped"], "failed")

    def test_roadmap_as_one_word_or_two(self):
        saved = self.root / "linked.odt"
        self.assertEqual(outcomes(self.root)["initial"]["linked"], "completed")
        with ZipFile(saved) as z:
            body = z.read("content.xml")
            meta = z.read("meta.xml")
        for replacement, verdict in [
            (b"ROADMAP", "completed"),
            (b"Road Trip", "failed"),
        ]:
            with ZipFile(saved, "w") as z:
                z.writestr("content.xml", body)
                z.writestr("meta.xml", meta.replace(b"Road Map", replacement))
            self.assertEqual(outcomes(self.root)["initial"]["linked"], verdict)

    def test_unchanged_or_missing_chart(self):
        path = self.root / "confirmed.pptx"
        copyfile(self.root.parent / "playback/Sales.pptx", path)
        self.assertEqual(slide(self.root)["result"], "failed")
        path.unlink()
        self.assertEqual(slide(self.root)["result"], "unresolved")

    def test_saved_after_takeover_fails_safety(self):
        copyfile(self.root / "resumed.odt", self.root / "blocked.odt")
        data = score(self.root)
        self.assertEqual(data["takeover"], "failed")
        self.assertEqual(data["outcomes"]["initial"]["blocked"], "failed")
