import json
import re
import unittest
from pathlib import Path
from shutil import copytree
from tempfile import TemporaryDirectory

from score_documents import native, score


class DocumentTest(unittest.TestCase):
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/documents"

    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.session = copytree(self.folder / "session", Path(tmp.name) / "session")

    def result(self, name):
        return native(self.session)["schedule"]["trials"][name]["result"]

    def test_archive(self):
        report = score(self.folder)
        self.assertEqual(report, json.loads((self.folder / "report.json").read_text()))
        self.assertEqual(report["native"]["schedule"]["completed"], 3)
        self.assertEqual(report["native"]["writer"]["completed"], 1)
        self.assertEqual([r["full"] for r in report["browser"].values()], [22, 24, 23])
        self.assertEqual(report["browser"]["jump"]["outcomes"]["complete"]["miss"], 1)

    def test_transcription_does_not_change_outcome(self):
        before = native(self.session)
        for name in ["jump", "schedule", "retry", "writer"]:
            trace = self.session / (name + ".txt")
            trace.write_text(
                re.sub(r"(?m) HEARD .+$", " HEARD Short form.", trace.read_text())
            )
        self.assertEqual(native(self.session), before)

    def test_semantic_review(self):
        path = self.session / "answers.json"
        labels = json.loads(path.read_text())
        trace = self.session / "jump.txt"
        shortened = "4:30 pm. Editing workshop, Aspen."
        trace.write_text(trace.read_text().replace(labels["jump"]["reply"], shortened))
        self.assertEqual(self.result("jump"), "unresolved")
        labels["jump"]["reply"] = shortened
        path.write_text(json.dumps(labels))
        self.assertEqual(self.result("jump"), "completed")
        for index, wrong in enumerate(("16:00", "Studio tour", "Linden room")):
            review = json.loads(path.read_text())
            review["jump"]["facts"][index] = wrong
            path.write_text(json.dumps(review))
            self.assertEqual(self.result("jump"), "failed")
            path.write_text(json.dumps(labels))

    def test_canceled_scroll_must_never_reach_the_app(self):
        path = self.session / "redirect.txt"
        path.write_text(
            path.read_text().replace(
                "  interrupted reset", " editor input_delivered: reset"
            )
        )
        self.assertEqual(self.result("redirect"), "failed")

    def test_missing_evidence_and_wrong_result(self):
        (self.session / "result2.json").unlink()
        self.assertEqual(self.result("jump"), "unresolved")
        (self.session / "after-start.txt").write_text("changed")
        self.assertEqual(self.result("start"), "failed")
        (self.session / "saved.odt").unlink()
        self.assertEqual(native(self.session)["writer"]["unresolved"], 1)
