import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path
from unittest.mock import patch

from score_editing import media, prompts, verify_project


class EditingTest(unittest.TestCase):
    folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/editing"

    def project(self, stage):
        root = ET.parse(self.folder / f"{stage}.mlt").getroot()
        self.assertTrue(verify_project(root, stage))
        return root

    def test_selected_segment_only(self):
        self.project("split")
        self.project("color")
        root = self.project("gain")
        a, b = root.findall("chain")
        volume = b.findall("filter")[1]
        b.remove(volume)
        a.append(volume)
        self.assertFalse(verify_project(root, "gain"))

    def test_reject_partial_range_or_scale(self):
        root = self.project("render")
        root.find("chain").set("in", "00:00:00.000")
        self.assertFalse(verify_project(root, "render"))
        for field, value in (("av.s", "1"), ("level", "20"), ("av.b", "1")):
            root = self.project("gain")
            root.find(f".//filter/property[@name='{field}']").text = value
            self.assertFalse(verify_project(root, "gain"))
        root = self.project("gain")
        ET.SubElement(root.find(".//filter"), "property", name="disable").text = "1"
        self.assertFalse(verify_project(root, "gain"))

    def test_transcript_and_duration_do_not_award_or_remove_credit(self):
        rows = {
            "short": {
                "speech_end": 732,
                "asr": "Please complete.",
                "raw": 1,
                "done": True,
            },
            "missing": {"raw": 1, "done": True},
            "exact": {
                "speech_end": 2250,
                "asr": "Please complete the exercise shown on the screen.",
                "raw": 0,
                "done": True,
            },
        }
        outcome = prompts(rows)
        self.assertEqual(outcome["532"]["full"], 1)
        self.assertEqual(outcome["unknown"]["full"], 1)
        self.assertEqual(outcome["2050"]["full"], 0)

    def test_missing_export(self):
        with tempfile.TemporaryDirectory() as tmp:
            self.assertFalse(media(Path(tmp))["verified"])

    def test_decoded_result(self):
        raw = b'{"streams":[{"codec_type":"video","width":480,"height":270,"duration":11,"nb_frames":33},{"codec_type":"audio","duration":11}]}'
        for db, psnr, ok in [(2, 38, True), (0, 38, False), (2, 24, False)]:
            with (
                patch("score_editing.subprocess.check_output", return_value=raw),
                patch("score_editing.level", side_effect=[db - 24, -24]),
                patch(
                    "score_editing.similarity", side_effect=[(28, 27), (psnr, psnr - 1)]
                ),
            ):
                self.assertEqual(media(self.folder)["verified"], ok)
