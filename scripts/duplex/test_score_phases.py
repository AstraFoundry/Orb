import json
import re
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from desktop_geometry import pane_shift, position
from score_phases import recipe, score, timing

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/phases"


class MeasuredPhases(unittest.TestCase):
    def test_review_and_interruption_costs(self):
        report = score(archive)
        self.assertEqual(report, json.loads((archive / "report.json").read_text()))
        self.assertEqual(list(report["outcomes"].values()), ["completed"] * 6)
        self.assertTrue(all(report["unchanged_during_interruption"].values()))
        clocks = report["timing"]
        self.assertEqual(clocks["baseline"]["reviewed_steps_ms"]["operator"], 25073)
        self.assertEqual(clocks["aligned"]["outside_review_ms"], 20612)
        self.assertEqual(clocks["retake"]["last_step_to_pcm_ms"], 1373)
        self.assertEqual(
            [
                entry["ms"]
                for row in clocks.values()
                for entry in row["cancelled_before_input"]
            ],
            [188, 154, 187],
        )

    def test_cancellation_needs_complete_evidence(self):
        log = (archive / "redirect.txt").read_text()
        for invalid in (
            re.sub(r"(?m)^\d+ INPUT_END .*?$", "", log, count=1),
            log.replace("REVIEW_END true", "REVIEW_END cancelled", 1),
            log.replace("REVIEW_END true", "REVIEW_END false", 1),
            log.replace("INPUT_BEGIN click", "INPUT_BEGIN key", 1),
            log.replace(" interrupted ", " input_delivered "),
        ):
            with self.assertRaises(ValueError):
                timing(invalid)

    def test_ingredient_quantities_allow_shorthand(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "edited.txt"
            self.assertEqual(recipe(path), "unresolved")
            correct = (
                (archive / "recipe-saved.txt")
                .read_text()
                .replace("125 g", "125g")
                .replace("80 g", "80.0 grams")
                .replace("Two eggs", "2 eggs")
            )
            path.write_text(correct)
            self.assertEqual(recipe(path), "completed")
            for wrong in ("90 g", "80 mg", "8 grams", "80", "80 g\nHoney 20 g"):
                path.write_text(correct.replace("80.0 grams", wrong))
                self.assertEqual(recipe(path), "failed")


class PaneCoordinates(unittest.TestCase):
    def test_cached_pane_origin(self):
        frame = (0, 0, 1360, 960)
        client = (0, 24)
        panel = (0, 51, 1360, 909)
        shift = pane_shift(frame, panel, (0, 24, 1360, 909), panel)
        self.assertEqual(shift, (0, 27))
        target = (276, 345, 591, 370)
        self.assertEqual(
            position(frame, client, (276, 318, 591, 370), target, shift), target
        )
        self.assertEqual(position(frame, client, target, target, shift), target)
        self.assertEqual(
            position(frame, client, (958, 181, 14, 740), (958, 157, 14, 740), shift),
            (958, 181, 14, 740),
        )
        self.assertIsNone(position(frame, client, (276, 310, 591, 370), target, shift))

    def test_only_a_full_matching_parent_can_anchor(self):
        frame = (180, 90, 600, 480)
        parent = (190, 120, 500, 380)
        relative = (10, 30, 500, 380)
        screen = (180, 105, 500, 380)
        self.assertEqual(pane_shift(frame, parent, screen, relative), (10, 15))
        self.assertIsNone(pane_shift(frame, parent, parent, relative))
        self.assertIsNone(pane_shift(frame, parent, screen, (10, 30, 500, 381)))
        self.assertIsNone(pane_shift(frame, parent, (180, 105, 500, 120), relative))
        self.assertIsNone(pane_shift(frame, None, screen, relative))
        self.assertIsNone(pane_shift((180, 90, 100, 100), parent, screen, relative))

    def test_real_control_locations(self):
        def controls(name):
            view = json.loads((archive / (name + ".json")).read_text())
            self.assertFalse(view["NoPreview"])
            return {
                tuple(i[k] for k in ("role", "label", "X", "Y", "W", "H"))
                for i in view["Items"]
            }

        after = controls("probe1")
        self.assertEqual(len(controls("probe0") & after), 57)
        self.assertEqual(len(controls("aligned0") & after), 133)
