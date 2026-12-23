"""Counterexamples for the offline native scene contribution check."""

import sys
import tempfile
import unittest
from pathlib import Path

import visibility
from trial_report import visual_check


def panel(color):
    return {"Tool": "pen", "Width": 2, "Color": color, "Points": [
        {"X": 0, "Y": 0, "Fill": True}, {"X": 1000, "Y": 0},
        {"X": 1000, "Y": 1000}, {"X": 0, "Y": 1000}, {"X": 0, "Y": 0},
    ]}


def pair(color):
    return {"Tool": "pen", "Width": 2, "Color": color, "Points": [
        {"X": 80, "Y": 130, "Glyph": "◆"}, {"X": 300, "Y": 350},
        {"X": 620, "Y": 530, "Glyph": "✈", "Move": True}, {"X": 900, "Y": 910},
    ]}


@unittest.skipUnless(sys.platform == "darwin", "uses the native macOS canvas")
class VisibilityTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(temp.cleanup)
        cls.binary = Path(temp.name) / "render"
        visibility.build(cls.binary)

    def test_visible_and_occluded(self):
        # Exact same objects and colors. Only the stacking order changes.
        foreground = pair("purple")
        base = panel("purple")
        positive = visibility.probe(self.binary, {"final": [base, foreground]})
        self.assertEqual(positive["status"], "contributes")
        self.assertEqual([c["point"] for c in positive["components"]], [0, 0, 2])
        negative = visibility.probe(self.binary, {"final": [foreground, base]})
        self.assertEqual(negative["status"], "invisible")
        self.assertEqual(negative["hidden"], 2)
        self.assertEqual([c["pixels"] for c in negative["components"][:2]], [0, 0])

    def test_projection_keeps_both_matching_and_distinct_paths_visible(self):
        stroke = {"Tool": "pen", "Width": 3, "Color": "red",
                  "Points": [{"X": 40, "Y": 100}, {"X": 800, "Y": 100}]}
        for color in ("red", "mint"):
            result = visibility.probe(self.binary, {"Marks": [panel(color), stroke]})
            self.assertEqual(result["status"], "contributes")
            self.assertGreater(result["components"][1]["peak"], 2)
            self.assertGreater(result["components"][1]["pixels"], 0)
            self.assertEqual(len(result["components"]), 2)

    def test_missing_or_empty_is_not_success(self):
        self.assertEqual(visibility.probe(self.binary, {"final": None})["status"], "empty")
        with self.assertRaises(KeyError):
            visibility.probe(self.binary, {"response": "done"})
        with self.assertRaises(ValueError):
            visibility.probe(self.binary, {"Marks": [], "Preview": pair("gray")})

    def test_scheduled_stack_and_reveal_across_paint_changes(self):
        cache = set()
        old = panel("orange")
        lower = panel("mint")
        upper = panel("blue")
        row = visibility.inspect(self.binary, {"final": [lower, upper]}, cache)
        self.assertEqual(row["legacy_status"], "invisible")
        self.assertEqual(row["status"], "occluded")
        self.assertEqual(row["occluded"], 1)
        self.assertEqual(visual_check(row, {}, {})[0], "uncertain")
        self.assertEqual(visual_check(row, {"occluded": 0}, {})[0], "fail")
        self.assertEqual(visual_check(row, {"occluded": 1}, {})[0], "pass")
        self.assertEqual(visual_check(row, {"occluded": 2}, {})[0], "fail")
        for mark, expected in ((lower, "pass"), (old, "fail"), (upper, "fail")):
            exposed = visibility.inspect(self.binary, {"final": [mark]}, cache)
            self.assertEqual(exposed["status"], "contributes")
            self.assertEqual(visual_check(exposed, {"reveal_from": 1}, {1: (row, "pass")})[0], expected)
            self.assertEqual(visual_check(exposed, {"occluded": 1}, {})[0], "fail")

    def test_compound_subpaths_covered_and_partly_revealed(self):
        cache = set()
        icons = pair("indigo")
        cover = panel("orange")
        cover["Points"][0].update(Move=True, Color="orange")
        compound = dict(icons, Points=icons["Points"] + cover["Points"])
        stacked = visibility.inspect(self.binary, {"final": [compound]}, cache)
        self.assertEqual(visual_check(stacked, {"occluded": 2}, {})[0], "pass")
        scene = visibility.inspect(self.binary, {"final": [icons]}, cache)
        previous = {3: (stacked, "pass")}
        self.assertEqual(visual_check(scene, {"reveal_from": 3}, previous)[0], "pass")
        partial = dict(icons, Points=icons["Points"][2:])
        incomplete = visibility.inspect(self.binary, {"final": [partial]}, cache)
        self.assertEqual(visual_check(incomplete, {"reveal_from": 3}, previous)[0], "fail")

    def test_matching_paint_and_translucent_cover(self):
        same = panel("red")
        line = {"Tool": "pen", "Width": 3, "Color": "red",
                "Points": [{"X": 40, "Y": 100}, {"X": 800, "Y": 100}]}
        # An identical full-frame cover leaves no contrast. An open path
        # over a larger area has a visible border until a later cover.
        duplicate = visibility.inspect(self.binary, {"final": [same, same]}, set())
        self.assertEqual(duplicate["status"], "invisible")
        self.assertEqual(visual_check(duplicate, {"occluded": 2}, {})[0], "fail")
        visible = visibility.inspect(self.binary, {"final": [same, line]}, set())
        self.assertEqual(visible["status"], "contributes")
        self.assertEqual(visual_check(visible, {"occluded": 1}, {})[0], "fail")
        hidden = visibility.inspect(self.binary, {"final": [same, line, panel("blue")]}, set())
        self.assertEqual(hidden["legacy_status"], "invisible")
        self.assertEqual(hidden["status"], "occluded")
        self.assertEqual(hidden["hidden"], 2)
        self.assertEqual(visual_check(hidden, {}, {})[0], "uncertain")
        self.assertEqual(visual_check(hidden, {"occluded": 1}, {})[0], "fail")
        self.assertEqual(visual_check(hidden, {"occluded": 2}, {})[0], "pass")
        marker = dict(panel("cyan"), Tool="marker")
        transparent = visibility.inspect(self.binary, {"final": [line, marker]}, set())
        self.assertEqual(transparent["status"], "contributes")
        self.assertEqual(visual_check(transparent, {"occluded": 1}, {})[0], "fail")

    def test_same_paint_with_an_observable_upper_layer(self):
        line = {"Tool": "pen", "Width": 3, "Color": "red",
                "Points": [{"X": 40, "Y": 100}, {"X": 800, "Y": 100}]}
        row = visibility.inspect(self.binary, {"final": [line, panel("red")]}, set())
        self.assertEqual(visual_check(row, {"occluded": 1}, {})[0], "pass")
