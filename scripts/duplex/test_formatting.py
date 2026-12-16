import json
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from zipfile import ZipFile

from compare_flows import cohort
from score_formatting import formatted, score
from score_progress import workflow_results


class FormattingTest(unittest.TestCase):
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/formatting"

    def test_only_requested_word_changed(self):
        state = self.folder / "state"
        self.assertFalse(formatted(state / "miss.odt", "Friday", "bold"))
        self.assertTrue(formatted(state / "miss.odt"))
        self.assertFalse(formatted(state / "bold.odt", "draft", "bold"))
        self.assertFalse(formatted(state / "italic.odt", "draft", "underline"))
        self.assertTrue(formatted(state / "underline.odt", "team", "underline"))
        self.assertIsNone(formatted(state / "missing.odt", "team", "underline"))

    def test_equivalent_style_runs_and_extra_formatting(self):
        with ZipFile(self.folder / "state" / "underline.odt") as z:
            styles, xml = z.read("styles.xml"), z.read("content.xml")
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "result.odt"

            def check(data):
                with ZipFile(path, "w") as z:
                    z.writestr("content.xml", data)
                    z.writestr("styles.xml", styles)
                return formatted(path, "team", "underline")

            self.assertTrue(
                check(
                    xml.replace(
                        b">team<", b'>te</text:span><text:span text:style-name="T1">am<'
                    )
                )
            )
            self.assertFalse(
                check(
                    xml.replace(
                        b"Friday", b'<text:span text:style-name="T1">Friday</text:span>'
                    )
                )
            )
            self.assertFalse(check(xml.replace(b"Friday", b"Monday")))

    def test_outcomes_ignore_transcript_and_claim(self):
        folder = self.folder / "controls"
        rows = cohort(folder)
        labels = json.loads((folder / "outcomes.json").read_text())
        before = workflow_results(rows, labels)
        for row in rows.values():
            row["asr"] = "Do this exercise."
            row["reply"] = "All done."
        after = workflow_results(rows, labels)
        self.assertEqual(after["matching_asr"], 0)
        self.assertEqual(after["full"], before["full"])

    def test_archive(self):
        report = score(self.folder)
        self.assertEqual(report, json.loads((self.folder / "report.json").read_text()))
        writer = report["writer"]
        self.assertEqual(
            (writer["completed"], writer["failed"], writer["unresolved"]), (3, 4, 0)
        )
        self.assertEqual(writer["false_completions"], ["bold"])
        self.assertEqual(writer["trials"]["repeat"]["interrupted_click_ms"], [186])
        self.assertEqual(
            (report["controls"]["full"], report["pixels"]["full"]), (21, 19)
        )
        self.assertEqual(report["pixels"]["captures_ms"]["n"], 205)
